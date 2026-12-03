package proxy_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"flokk/internal/daemon"
	"flokk/internal/device"
	"flokk/internal/fakedevice"
	"flokk/internal/nodeconn"
	"flokk/internal/proxy"
	"flokk/internal/transport"
)

// target is what the proxy's dialer asks the daemon for: nodeconn.Choose
// normalizes "fake" to this, so direct clients share the proxy's hub.
var target = daemon.Target{Kind: "tcp", Addr: "fake:4403"}

type harness struct {
	sock string
	addr string // the proxy's TCP address
}

// start runs a daemon over d and a proxy in front of it until the test ends.
func start(t *testing.T, d *fakedevice.Device) *harness {
	t.Helper()
	dir, err := os.MkdirTemp("", "px")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	h := &harness{sock: filepath.Join(dir, "d.sock")}
	srv := &daemon.Server{
		Version:       "test",
		Dial:          func(daemon.Target) (transport.Dialer, error) { return d.Dialer(), nil },
		DeviceOptions: func(o *device.Options) { o.ReconnectDelay = 10 * time.Millisecond },
	}
	ln, err := daemon.Listen(h.sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	daemonDone := make(chan struct{})
	go func() { srv.Serve(ctx, ln); close(daemonDone) }()

	dial, err := nodeconn.DaemonDial{Socket: h.sock, Version: "test"}.RawDialer(nodeconn.Flags{Host: "fake"}, false, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h.addr = pln.Addr().String()
	proxyDone := make(chan struct{})
	go func() { (&proxy.Server{Dial: dial}).Serve(ctx, pln); close(proxyDone) }()
	t.Cleanup(func() {
		cancel()
		<-proxyDone
		<-daemonDone
	})
	return h
}

func clientOpts() device.Options {
	return device.Options{RebootGrace: 50 * time.Millisecond, ReconnectDelay: 10 * time.Millisecond}
}

// phone opens a client through the proxy, as the iOS app connects over TCP.
func (h *harness) phone(t *testing.T) *device.Client {
	t.Helper()
	return h.open(t, func(ctx context.Context) (transport.Conn, error) { return transport.DialTCP(ctx, h.addr, nil) })
}

// direct opens a client straight to the daemon, as flokk commands do.
func (h *harness) direct(t *testing.T) *device.Client {
	t.Helper()
	return h.open(t, func(ctx context.Context) (transport.Conn, error) {
		conn, _, err := daemon.Connect(ctx, h.sock, daemon.Hello{Version: "test", Target: target})
		return conn, err
	})
}

func (h *harness) open(t *testing.T, dial transport.Dialer) *device.Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := device.Open(ctx, dial, clientOpts())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func text(s string) *pb.MeshPacket {
	return &pb.MeshPacket{From: 42, To: device.Broadcast, Id: rand.Uint32() | 1,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: []byte(s)}}}
}

// next returns the text of the next packet c receives.
func next(t *testing.T, c *device.Client) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var got string
	err := c.Listen(ctx, func(m *pb.FromRadio) error {
		got = string(m.GetPacket().GetDecoded().GetPayload())
		return errors.New("got one")
	})
	if got == "" {
		t.Fatalf("no packet: %v", err)
	}
	return got
}

func TestPhoneSharesTheDaemonLink(t *testing.T) {
	d := fakedevice.New()
	h := start(t, d)
	phone := h.phone(t)
	cmd := h.direct(t)
	if d.Dials() != 1 {
		t.Fatal("node dials", d.Dials())
	}
	if got := phone.State().Self().GetUser().GetLongName(); got != "Test Node" {
		t.Fatal(got)
	}
	d.Inject(text("hi"))
	if next(t, phone) != "hi" || next(t, cmd) != "hi" {
		t.Fatal()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := phone.SendText(ctx, "from phone", device.Broadcast, 0, false); err != nil {
		t.Fatal(err)
	}
	if got := next(t, cmd); got != "from phone" {
		t.Fatal("echo", got)
	}
	if !slices.ContainsFunc(d.Texts(), func(p *pb.MeshPacket) bool { return string(p.GetDecoded().GetPayload()) == "from phone" }) {
		t.Fatal("the node did not get the phone's text")
	}
}

// clients is how many clients the daemon has on its one link.
func (h *harness) clients(t *testing.T) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	r, err := daemon.Request(ctx, h.sock, daemon.Hello{Op: daemon.OpStatus})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Status.Links) != 1 {
		t.Fatalf("links: %+v", r.Status.Links)
	}
	return r.Status.Links[0].Clients
}

func TestPhoneDisconnectFreesTheSession(t *testing.T) {
	h := start(t, fakedevice.New())
	phone := h.phone(t)
	if n := h.clients(t); n != 1 {
		t.Fatal("clients", n)
	}
	phone.Close()
	deadline := time.Now().Add(3 * time.Second)
	for h.clients(t) != 0 {
		if time.Now().After(deadline) {
			t.Fatal("the daemon still has the phone's session")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNodeDropReachesThePhone(t *testing.T) {
	d := fakedevice.New()
	h := start(t, d)
	phone := h.phone(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go func() {
		time.Sleep(50 * time.Millisecond)
		d.DropLink()
		for d.Dials() < 2 {
			time.Sleep(5 * time.Millisecond)
		}
		for ctx.Err() == nil { // until the phone is back and hears it
			d.Inject(text("after"))
			time.Sleep(50 * time.Millisecond)
		}
	}()
	var got string
	err := phone.Listen(ctx, func(m *pb.FromRadio) error {
		got = string(m.GetPacket().GetDecoded().GetPayload())
		cancel()
		return nil
	})
	if err != nil || got != "after" {
		t.Fatal(got, err)
	}
	if d.Dials() != 2 {
		t.Fatal("node dials", d.Dials())
	}
}

// logs collects Logf output.
type logs struct {
	mu    sync.Mutex
	lines []string
}

func (l *logs) logf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

func (l *logs) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.lines, "\n")
}

// serveOnly runs s on a fresh listener; the returned func stops it and
// reports whether Serve returned nil within a second.
func serveOnly(t *testing.T, s *proxy.Server) (addr string, stop func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, ln) }()
	stop = func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(time.Second):
			return errors.New("Serve did not return")
		}
	}
	t.Cleanup(func() { stop() })
	return ln.Addr().String(), stop
}

// readsEOF reports whether conn is closed by the other side within a second.
func readsEOF(t *testing.T, conn net.Conn) {
	t.Helper()
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("read: %v, want EOF", err)
	}
}

func TestDialFailureClosesThePhone(t *testing.T) {
	var l logs
	addr, _ := serveOnly(t, &proxy.Server{
		Dial: func(context.Context) (net.Conn, error) { return nil, errors.New("boom") },
		Logf: l.logf,
	})
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	readsEOF(t, conn)
	if !strings.Contains(l.String(), "boom") {
		t.Fatalf("log: %q", l.String())
	}
}

func TestServeStopsOnCancel(t *testing.T) {
	session, peer := net.Pipe() // stands in for a daemon session that stays open
	t.Cleanup(func() { session.Close(); peer.Close() })
	accepted := make(chan struct{})
	addr, stop := serveOnly(t, &proxy.Server{Dial: func(context.Context) (net.Conn, error) {
		close(accepted)
		return session, nil
	}})
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	<-accepted
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	readsEOF(t, conn)
}
