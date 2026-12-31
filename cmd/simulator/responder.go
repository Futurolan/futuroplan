package main

import (
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"syscall"
)

// The simulator owns every address without configuring any of them: it reads
// the raw frames of its virtual network, and answers ARP, ping and SNMP itself.

const (
	etherIPv4 = 0x0800
	etherARP  = 0x0806
)

type responder struct {
	mac    [6]byte
	exists func(netip.Addr) bool
	// answers is asked once per ping.
	answers func(netip.Addr) bool
	// snmp answers a request, nil when the device stays silent.
	snmp func(netip.Addr, []byte) []byte
}

// reply returns the frame answering the given one, or nil.
func (r *responder) reply(in []byte) []byte {
	if len(in) < 14 {
		return nil
	}
	switch binary.BigEndian.Uint16(in[12:]) {
	case etherARP:
		return r.replyARP(in)
	case etherIPv4:
		return r.replyIP(in)
	}
	return nil
}

func (r *responder) replyARP(in []byte) []byte {
	const size = 14 + 28
	// Request, for IPv4 over Ethernet.
	if len(in) < size || string(in[14:22]) != "\x00\x01\x08\x00\x06\x04\x00\x01" {
		return nil
	}
	// A silent device still has an address: its pings time out, as they do
	// behind a router.
	target := netip.AddrFrom4([4]byte(in[38:42]))
	if !r.exists(target) {
		return nil
	}
	out := make([]byte, size)
	copy(out, in[6:12])
	copy(out[6:], r.mac[:])
	copy(out[12:], in[12:21])
	out[21] = 2 // reply
	copy(out[22:], r.mac[:])
	copy(out[28:], in[38:42])
	copy(out[32:], in[22:32])
	return out
}

func (r *responder) replyIP(in []byte) []byte {
	ip := in[14:]
	if len(ip) < 20 || ip[0]>>4 != 4 {
		return nil
	}
	header, total := int(ip[0]&0x0f)*4, int(binary.BigEndian.Uint16(ip[2:]))
	fragment := binary.BigEndian.Uint16(ip[6:])&0x3fff != 0
	if header < 20 || total < header+8 || total > len(ip) || fragment {
		return nil
	}
	switch ip[9] {
	case syscall.IPPROTO_UDP:
		return r.replySNMP(in)
	case syscall.IPPROTO_ICMP:
		return r.replyPing(in)
	}
	return nil
}

func (r *responder) replyPing(in []byte) []byte {
	ip := in[14:]
	header, total := int(ip[0]&0x0f)*4, int(binary.BigEndian.Uint16(ip[2:]))
	icmp := ip[header:total]
	if icmp[0] != 8 || icmp[1] != 0 || !r.answers(netip.AddrFrom4([4]byte(ip[16:20]))) {
		return nil
	}
	out, body := r.packet(in, syscall.IPPROTO_ICMP, len(icmp))
	copy(body, icmp)
	body[0], body[2], body[3] = 0, 0, 0 // echo reply
	binary.BigEndian.PutUint16(body[2:], checksum(body))
	return out
}

// packet prepares the answer to a packet: the whole frame, and its content to
// fill in.
func (r *responder) packet(in []byte, protocol byte, size int) (out, body []byte) {
	ip := in[14:]
	out = make([]byte, 14+20+size)
	copy(out, in[6:12])
	copy(out[6:], r.mac[:])
	binary.BigEndian.PutUint16(out[12:], etherIPv4)
	h := out[14:34]
	h[0] = 0x45
	binary.BigEndian.PutUint16(h[2:], uint16(20+size)) // #nosec G115 -- at most one packet
	h[8], h[9] = 64, protocol
	copy(h[12:], ip[16:20])
	copy(h[16:], ip[12:16])
	binary.BigEndian.PutUint16(h[10:], checksum(h))
	return out, out[34:]
}

func checksum(b []byte) uint16 {
	var sum uint32
	for ; len(b) >= 2; b = b[2:] {
		sum += uint32(b[0])<<8 | uint32(b[1])
	}
	if len(b) == 1 {
		sum += uint32(b[0]) << 8
	}
	for sum > 0xffff {
		sum = sum>>16 + sum&0xffff
	}
	return ^uint16(sum) // #nosec G115 -- folded above
}

func virtualInterface(network netip.Prefix) (*net.Interface, error) {
	list, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for _, i := range list {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil && network.Contains(p.Addr()) {
				return &i, nil
			}
		}
	}
	// Refusing here guarantees that no frame ever reaches a real network.
	return nil, errors.New("aucune interface dans " + network.String() + " : lancer le simulateur avec `make sim` ou `make trial`")
}

// serve answers until the socket fails.
func (r *responder) serve(iface *net.Interface) error {
	copy(r.mac[:], iface.HardwareAddr)
	proto := uint16(syscall.ETH_P_ALL<<8 | syscall.ETH_P_ALL>>8) // network byte order
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, int(proto))
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	if err := syscall.Bind(fd, &syscall.SockaddrLinklayer{Protocol: proto, Ifindex: iface.Index}); err != nil {
		return err
	}
	buf := make([]byte, 65536)
	for {
		n, from, err := syscall.Recvfrom(fd, buf, 0)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if ll, ok := from.(*syscall.SockaddrLinklayer); !ok || ll.Pkttype == syscall.PACKET_OUTGOING {
			continue
		}
		if out := r.reply(buf[:n]); out != nil {
			// A frame that cannot be sent is a lost packet, not a failure.
			_ = syscall.Sendto(fd, out, 0, &syscall.SockaddrLinklayer{Ifindex: iface.Index, Halen: 6})
		}
	}
}
