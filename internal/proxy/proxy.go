// Package proxy serves the daemon's node link to TCP clients such as the
// Meshtastic apps. Each connection gets its own daemon session, whose bytes
// after the hello are the node's framed ToRadio/FromRadio stream, so the
// proxy relays bytes without decoding them.
package proxy

import (
	"context"
	"io"
	"net"
	"sync"
)

// Server relays each accepted connection to its own daemon session.
type Server struct {
	Dial func(ctx context.Context) (net.Conn, error) // one daemon session per connection
	Logf func(format string, args ...any)            // nil: no logging
}

func (s *Server) logf(format string, args ...any) {
	if s.Logf != nil {
		s.Logf(format, args...)
	}
}

// Serve accepts on ln until ctx ends, then closes ln and every open
// connection (both sides), waits for the relays and returns nil. An Accept
// error other than the shutdown closes everything and returns that error.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	t := &tracker{conns: map[net.Conn]struct{}{}}
	var wg sync.WaitGroup
	defer wg.Wait()
	defer context.AfterFunc(ctx, func() {
		ln.Close()
		t.closeAll()
	})()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			cancel()
			return err
		}
		if !t.add(c) {
			c.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.relay(ctx, c, t)
		}()
	}
}

// relay connects phone to a daemon session and copies both ways until
// either side closes, then closes both.
func (s *Server) relay(ctx context.Context, phone net.Conn, t *tracker) {
	defer t.remove(phone)
	defer phone.Close()
	who := phone.RemoteAddr()
	s.logf("%s connected", who)
	defer s.logf("%s disconnected", who)
	session, err := s.Dial(ctx)
	if err != nil {
		s.logf("%s: %v", who, err)
		return
	}
	if !t.add(session) { // shutting down
		session.Close()
		return
	}
	defer t.remove(session)
	defer session.Close()
	done := make(chan struct{}, 2)
	go func() { io.Copy(session, phone); done <- struct{}{} }()
	go func() { io.Copy(phone, session); done <- struct{}{} }()
	<-done
	phone.Close()
	session.Close()
	<-done
}

// tracker holds the open connections so shutdown can close them.
type tracker struct {
	mu      sync.Mutex
	closing bool
	conns   map[net.Conn]struct{}
}

// add tracks c; false once shutdown has begun.
func (t *tracker) add(c net.Conn) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closing {
		return false
	}
	t.conns[c] = struct{}{}
	return true
}

func (t *tracker) remove(c net.Conn) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.conns, c)
}

func (t *tracker) closeAll() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closing = true
	for c := range t.conns {
		c.Close()
	}
}
