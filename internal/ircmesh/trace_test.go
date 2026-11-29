package ircmesh

import (
	"testing"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"meshtastik/internal/fakedevice"
)

const (
	hillNum  = 0x99
	relayNum = 7
)

// withHill is withNodes with remote node Hill (HIL1), reached through RLY1
// and answering back through a relay the node doesn't know.
func withHill(setup func(*fakedevice.Remote)) *fakedevice.Device {
	d := withNodes(newFake())
	d.ExtraNodes = append(d.ExtraNodes, &pb.NodeInfo{Num: relayNum, User: &pb.User{ShortName: "RLY1", LongName: "Relay"}})
	r := fakedevice.NewRemote(hillNum, "Hill", "HIL1")
	r.Route, r.RouteBack = []uint32{relayNum}, []uint32{0x00009b0a}
	if setup != nil {
		setup(r)
	}
	d.Remotes = map[uint32]*fakedevice.Remote{hillNum: r}
	return d
}

func TestTraceRoute(t *testing.T) {
	d := withHill(nil)
	d.Config.Lora.HopLimit = 5
	h := newHarness(t, d, nil)
	c := h.dial(t)
	c.register("foo")
	c.send("TRACE hil1")
	c.expect(`^:ircmesh NOTICE Ricco :tracing the route to HIL1 \(up to 5 hops\)`)
	c.expect(`^:ircmesh NOTICE Ricco :traceroute to HIL1: Ricco → RLY1 \(10\.0 dB\) → HIL1 \(9\.0 dB\)$`)
	c.expect(`^:ircmesh NOTICE Ricco :back: HIL1 → !00009b0a \(10\.0 dB\) → Ricco \(9\.0 dB\)$`)
	c.expect(`^:ircmesh 262 Ricco ircmesh test :End of TRACE$`)
	reqs := h.d.RemoteRequests(hillNum)
	if len(reqs) != 1 || reqs[0].GetDecoded().GetPortnum() != pb.PortNum_TRACEROUTE_APP || reqs[0].GetHopLimit() != 5 {
		t.Fatalf("requests to Hill: %v", reqs)
	}
}

func TestTraceWithoutTargetOrToSelf(t *testing.T) {
	h := newHarness(t, withHill(nil), nil)
	c := h.dial(t)
	c.register("foo")
	c.send("TRACE")
	c.expect(`^:ircmesh 262 Ricco ircmesh test :End of TRACE$`)
	c.send("TRACE Ricco")
	c.expect(`^:ircmesh 262 Ricco ircmesh test :End of TRACE$`)
	c.send("TRACE nobody")
	c.expect(` 401 Ricco nobody :No such nick/channel$`)
	c.expectNone(`NOTICE`, 200*time.Millisecond)
	if n := len(h.d.RemoteRequests(hillNum)); n != 0 {
		t.Fatalf("%d traceroutes sent", n)
	}
}

func TestTraceRefusesASecondWhileOneWaits(t *testing.T) {
	h := newHarness(t, withHill(func(r *fakedevice.Remote) { r.Latency = 500 * time.Millisecond }), nil)
	c := h.dial(t)
	c.register("foo")
	c.send("TRACE HIL1")
	c.expect(`NOTICE Ricco :tracing the route to HIL1`)
	c.send("TRACE AS02")
	c.expect(`^:ircmesh NOTICE Ricco :can't trace the route to AS02: the traceroute to HIL1 is still waiting for an answer$`)
	c.expect(` 262 `)
	c.expect(`NOTICE Ricco :traceroute to HIL1: Ricco → RLY1`)
	c.expect(` 262 `)
	if n := len(h.d.RemoteRequests(hillNum)); n != 1 {
		t.Fatalf("%d traceroutes sent to Hill, want 1", n)
	}
}

func TestTraceFailure(t *testing.T) {
	h := newHarness(t, withHill(func(r *fakedevice.Remote) { r.Unreachable, r.FailWith = true, pb.Routing_MAX_RETRANSMIT }), nil)
	c := h.dial(t)
	c.register("foo")
	c.send("TRACE HIL1")
	c.expect(`^:ircmesh NOTICE Ricco :traceroute to HIL1 failed: .*no route to !00000099`)
	c.expect(` 262 Ricco ircmesh test :End of TRACE$`)
	c.send("TRACE HIL1") // the failed one no longer blocks
	c.expect(`NOTICE Ricco :tracing the route to HIL1`)
}

func TestTraceWhileLinkDown(t *testing.T) {
	h := newHarness(t, withHill(nil), nil)
	c := h.dial(t)
	c.register("foo")
	h.d.Update(func() { h.d.RefuseDials = true })
	h.d.DropLink()
	c.expect(`mesh link down`)
	c.send("TRACE HIL1")
	c.expect(`^:ircmesh NOTICE Ricco :can't trace the route to HIL1: the mesh link is down$`)
	c.expect(` 262 `)
}
