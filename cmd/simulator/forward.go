package main

import (
	"context"
	"io"
	"net"
	"time"
)

// forward passes the connections on to the application of a trial. Docker only
// publishes the ports of a container on the network of its gateway, which is
// the simulator there.
func forward(ctx context.Context, listener net.Listener, to string) error {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	for {
		in, err := listener.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer func() { _ = in.Close() }()
			out, err := dialer.DialContext(ctx, "tcp", to)
			if err != nil {
				return
			}
			defer func() { _ = out.Close() }()
			// Either end closes both: the application notices a closed browser.
			done := make(chan struct{}, 2)
			pass := func(w io.Writer, r io.Reader) { _, _ = io.Copy(w, r); done <- struct{}{} }
			go pass(out, in)
			go pass(in, out)
			<-done
		}()
	}
}
