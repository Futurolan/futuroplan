package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"syscall"
	"time"
)

// check really pings every simulated device, from another container, and
// lists the silent ones.
func check(w io.Writer, f *fleet) error {
	// Unprivileged ping socket, like the application.
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, syscall.IPPROTO_ICMP)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.Close(fd) }()
	if err := syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Usec: 100_000}); err != nil {
		return err
	}
	answered := map[netip.Addr]bool{}
	// Small batches: a burst would overflow the ARP queue of the kernel.
	const batch = 50
	for start := 0; start < len(f.devices); start += batch {
		group := f.devices[start:min(start+batch, len(f.devices))]
		for i, d := range group {
			msg := []byte{8, 0, 0, 0, 0, 0, 0, byte(i), 'F', 'P'} // #nosec G115 -- below 50
			binary.BigEndian.PutUint16(msg[2:], checksum(msg))
			if err := syscall.Sendto(fd, msg, 0, &syscall.SockaddrInet4{Addr: d.ip.As4()}); err != nil {
				return fmt.Errorf("%s: %w", d.ip, err)
			}
		}
		buf := make([]byte, 1500)
		deadline := time.Now().Add(500 * time.Millisecond)
		for received := 0; received < len(group) && time.Now().Before(deadline); {
			_, from, err := syscall.Recvfrom(fd, buf, 0)
			if errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EINTR) {
				continue
			}
			if err != nil {
				return err
			}
			if a, ok := from.(*syscall.SockaddrInet4); ok && !answered[netip.AddrFrom4(a.Addr)] {
				answered[netip.AddrFrom4(a.Addr)] = true
				received++
			}
		}
	}
	for _, d := range f.devices {
		if !answered[d.ip] {
			_, _ = fmt.Fprintf(w, "muet : %s (%s)\n", d.name, d.ip)
		}
	}
	_, _ = fmt.Fprintf(w, "%d réponses sur %d\n", len(answered), len(f.devices))
	return nil
}
