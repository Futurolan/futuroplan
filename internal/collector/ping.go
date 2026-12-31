// Package collector checks the devices of the active event and keeps their
// state in memory.
package collector

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"time"
)

// ErrSilent is returned when a device did not answer in time. Any other error
// means that the check itself could not be made.
var ErrSilent = errors.New("no answer")

// Pinger sends one check to an address and waits for the answer.
type Pinger interface {
	Ping(ctx context.Context, to netip.Addr, timeout time.Duration) (time.Duration, error)
}

// ICMP sends pings without any privilege, through the ping sockets of Linux.
// The kernel fills in the checksum, and only gives back our own answers.
type ICMP struct {
	v4, v6 family
}

// NewICMP returns a pinger that opens its sockets when needed.
func NewICMP() *ICMP {
	return &ICMP{
		v4: family{domain: syscall.AF_INET, protocol: syscall.IPPROTO_ICMP, request: 8, reply: 0},
		v6: family{domain: syscall.AF_INET6, protocol: syscall.IPPROTO_ICMPV6, request: 128, reply: 129},
	}
}

// Ping implements Pinger.
func (p *ICMP) Ping(ctx context.Context, to netip.Addr, timeout time.Duration) (time.Duration, error) {
	if to.Is4() {
		return p.v4.ping(ctx, to, timeout)
	}
	return p.v6.ping(ctx, to, timeout)
}

type family struct {
	domain, protocol int
	request, reply   byte

	mu      sync.Mutex
	conn    *net.UDPConn
	last    uint64
	waiting map[token]chan time.Time
}

// token is unique for each ping: an old answer is never taken for a new one.
type token [16]byte

const headerSize = 8

func (f *family) open() (*net.UDPConn, error) {
	if f.conn != nil {
		return f.conn, nil
	}
	fd, err := syscall.Socket(f.domain, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC|syscall.SOCK_NONBLOCK, f.protocol)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	file := os.NewFile(uintptr(fd), "ping") // #nosec G115 -- a descriptor is positive
	defer func() { _ = file.Close() }()     // FilePacketConn makes a copy
	pc, err := net.FilePacketConn(file)
	if err != nil {
		return nil, err
	}
	conn, ok := pc.(*net.UDPConn)
	if !ok {
		_ = pc.Close()
		return nil, errors.New("unexpected type of ping socket")
	}
	f.conn = conn
	go f.receive(conn)
	return conn, nil
}

// receive gives each answer to the ping that waits for it.
func (f *family) receive(conn *net.UDPConn) {
	buf := make([]byte, 1500)
	for {
		n, _, err := conn.ReadFromUDPAddrPort(buf)
		now := time.Now()
		f.mu.Lock()
		if err != nil {
			// The next ping opens another socket.
			_ = conn.Close()
			if f.conn == conn {
				f.conn = nil
			}
			f.mu.Unlock()
			return
		}
		if n >= headerSize+len(token{}) && buf[0] == f.reply {
			var t token
			copy(t[:], buf[headerSize:])
			if c := f.waiting[t]; c != nil {
				delete(f.waiting, t)
				c <- now // has room for it
			}
		}
		f.mu.Unlock()
	}
}

// send registers the ping before sending it: the answer may be very quick.
func (f *family) send(to netip.Addr) (t token, answer chan time.Time, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	conn, err := f.open()
	if err != nil {
		return t, nil, err
	}
	f.last++
	_, _ = rand.Read(t[:8]) // never fails
	binary.BigEndian.PutUint64(t[8:], f.last)
	msg := make([]byte, headerSize, headerSize+len(t))
	msg[0] = f.request
	binary.BigEndian.PutUint16(msg[6:], uint16(f.last)) // #nosec G115 -- wraps on purpose
	msg = append(msg, t[:]...)
	answer = make(chan time.Time, 1)
	if f.waiting == nil {
		f.waiting = map[token]chan time.Time{}
	}
	f.waiting[t] = answer
	if _, err = conn.WriteToUDPAddrPort(msg, netip.AddrPortFrom(to, 0)); err != nil {
		delete(f.waiting, t)
	}
	return t, answer, err
}

func (f *family) ping(ctx context.Context, to netip.Addr, timeout time.Duration) (time.Duration, error) {
	start := time.Now()
	t, answer, err := f.send(to)
	if err != nil {
		return 0, err
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case at := <-answer:
		return at.Sub(start), nil
	case <-timer.C:
		err = ErrSilent
	case <-ctx.Done():
		err = ctx.Err()
	}
	f.mu.Lock()
	delete(f.waiting, t)
	f.mu.Unlock()
	// It may have arrived at the very last moment.
	select {
	case at := <-answer:
		return at.Sub(start), nil
	default:
		return 0, err
	}
}

// explain says in French why a check could not be made.
func explain(err error) string {
	switch {
	case errors.Is(err, syscall.EPERM), errors.Is(err, syscall.EACCES):
		return "Le serveur n'a pas le droit d'envoyer des pings."
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "Le serveur n'a pas de route vers cette adresse."
	case errors.Is(err, syscall.ENETDOWN):
		return "Le réseau du serveur est coupé."
	case errors.Is(err, syscall.EINVAL):
		return "Cette adresse ne peut pas être interrogée."
	}
	return "Le serveur n'arrive pas à envoyer de ping."
}
