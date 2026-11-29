package ircmesh

import (
	"fmt"
	"strings"
	"testing"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
)

func TestAllNodesListsTheNodeDB(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.send("NICK foo")
	c.send("USER u 0 * :r")
	c.expect(`^:Ricco!ab2c9b0a@mesh JOIN :?&AllNodes$`)
	c.expect(` 332 Ricco &AllNodes :every node in the node DB · 2 nodes · 1 heard in the last 6h$`)
	c.expect(` 353 Ricco = &AllNodes :Ricco OLD AS02$`)
	c.expect(` 366 Ricco &AllNodes `)
	c.send("MODE &AllNodes")
	c.expect(` 324 Ricco &AllNodes :?\+mnt$`)
	c.send("LIST")
	c.expect(` 322 Ricco &AllNodes 3 :every node in the node DB`)
	c.send("WHO &allnodes")
	c.expect(` 352 Ricco &AllNodes 00000005 mesh ircmesh OLD H :0 Old node$`)
	c.send("WHOIS OLD")
	c.expect(` 319 Ricco OLD :?&AllNodes$`)
}

func TestAllNodesIsReadOnly(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.register("foo")
	n := len(h.d.Received())
	c.send("PRIVMSG &AllNodes :hello")
	c.expect(` 404 Ricco &AllNodes :Cannot send to channel`)
	c.send("TOPIC &AllNodes :new")
	c.expect(` 482 Ricco &AllNodes :The topic counts the nodes`)
	c.send("INVITE AS02 &AllNodes")
	c.expect(` 482 Ricco &AllNodes :Nodes are in &AllNodes while they are in the node DB$`)
	c.send("KICK &AllNodes AS02")
	c.expect(` 482 Ricco &AllNodes :Nodes are in &AllNodes while they are in the node DB$`)
	c.send("MODE &AllNodes +m")
	c.expect(` 482 Ricco &AllNodes :Only \+v and -v`)
	if got := len(h.d.Received()); got != n {
		t.Fatalf("%d packets sent to the node, want none", got-n)
	}
	c.send("PART &AllNodes")
	c.expect(`^:Ricco!ab2c9b0a@mesh PART :?&AllNodes$`)
	c.send("JOIN &AllNodes")
	c.expect(` 353 Ricco = &AllNodes :Ricco OLD AS02$`)
}

func TestAllNodesLeavesOutIgnoredNodes(t *testing.T) {
	d := withNodes(newFake())
	d.ExtraNodes[1].IsIgnored = true // OLD
	h := newHarness(t, d, nil)
	c := h.dial(t)
	c.register("foo")
	c.send("NAMES &AllNodes")
	c.expect(` 353 Ricco = &AllNodes :Ricco AS02$`)
	c.send("TOPIC &AllNodes")
	c.expect(` 332 Ricco &AllNodes :every node in the node DB · 1 node · 1 heard`)
	c.send("WHOIS OLD") // still a user
	c.expect(` 311 Ricco OLD `)
}

func TestAllNodesGainsNodesHeard(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.register("foo")
	h.d.Inject(rx(0x0a0b0c0d, 0, "new here"))
	c.expect(`^:n0c0d!0a0b0c0d@mesh JOIN :?#LongFast$`)
	c.expect(`^:n0c0d!0a0b0c0d@mesh JOIN :?&AllNodes$`)
	c.expect(`^:ircmesh TOPIC &AllNodes :every node in the node DB · 3 nodes · 2 heard in the last 6h$`)
	h.d.Inject(rx(0x0a0b0c0d, 0, "again"))
	c.expect(`PRIVMSG #LongFast :?again$`)
	c.send("NAMES &AllNodes")
	c.expect(` 353 Ricco = &AllNodes :Ricco OLD n0c0d AS02$`)
}

func TestAllNodesFollowsNodeDBReset(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.register("foo")
	h.d.Update(func() { h.d.ExtraNodes = nil })
	h.srv.requestRefresh()
	// OLD is in no other channel; AS02 still is in #Ryfylke
	c.expect(`^:OLD!00000005@mesh QUIT :no longer in the node DB$`)
	c.expect(`^:AS02!1bf0411d@mesh PART &AllNodes :no longer in the node DB$`)
	c.expect(`^:ircmesh TOPIC &AllNodes :every node in the node DB · 0 nodes · 0 heard`)
	c.send("NAMES &AllNodes")
	c.expect(` 353 Ricco = &AllNodes :?Ricco$`)
	c.send("NAMES #Ryfylke")
	c.expect(` 353 Ricco = #Ryfylke :Ricco AS02$`)
}

func TestNodeInNodeDBAgesOutWithoutQuitting(t *testing.T) {
	clk := &clock{}
	h := newHarness(t, withNodes(newFake()), func(c *Config) { c.Now = clk.now })
	c := h.dial(t)
	c.register("foo")
	clk.advance(6 * time.Hour)
	h.srv.age()
	c.expect(`^:AS02!1bf0411d@mesh PART #Ryfylke :not heard on this channel for 6h$`)
	c.expectNone(` QUIT `, 100*time.Millisecond)
	c.send("NAMES &AllNodes")
	c.expect(` 353 Ricco = &AllNodes :Ricco OLD AS02$`)
}

func TestAllNodesWithALargeNodeDB(t *testing.T) {
	d := newFake()
	const n = 500
	for i := range n {
		num := uint32(0x10000000 + i)
		d.ExtraNodes = append(d.ExtraNodes, &pb.NodeInfo{Num: num,
			User: &pb.User{ShortName: fmt.Sprintf("%04x", i), LongName: fmt.Sprintf("Node number %d of many", i)}})
	}
	h := newHarness(t, d, func(c *Config) { c.LongNicks = true })
	c := h.dial(t)
	c.register("foo")
	c.send("NAMES &AllNodes")
	seen := map[string]bool{}
	for {
		m := c.expect(` (353|366) Ricco (= )?&AllNodes :?(.*)$`)
		if m[1] == "366" {
			break
		}
		if len(m[0]) > 510 {
			t.Fatalf("line too long: %d bytes", len(m[0]))
		}
		for nick := range strings.FieldsSeq(m[3]) {
			seen[nick] = true
		}
	}
	if len(seen) != n+1 {
		t.Fatalf("NAMES listed %d nicks, want %d", len(seen), n+1)
	}
	c.send("PING :still-here")
	c.expect(`PONG ircmesh :?still-here$`)
}
