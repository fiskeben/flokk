package ircmesh

import (
	"regexp"
	"testing"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"meshtastik/internal/device"
)

// isReaction reports whether p is a Meshtastic reaction with emoji to the
// packet with id reply.
func isReaction(p *pb.MeshPacket, emoji string, reply uint32) bool {
	d := p.GetDecoded()
	return d.GetPortnum() == pb.PortNum_TEXT_MESSAGE_APP && string(d.GetPayload()) == emoji &&
		d.GetEmoji() == 1 && d.GetReplyId() == reply
}

func TestReactToChannelMessage(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.registerCaps("echo-message message-tags")
	plain := h.dial(t)
	plain.register("bar")
	p := rx(arveNum, 4, "hello")
	h.d.Inject(p)
	id := c.expect(`^@msgid=(\S+) :AS02!1bf0411d@mesh PRIVMSG #Ryfylke :?hello$`)[1]
	plain.expect(`PRIVMSG #Ryfylke :?hello$`)

	c.send("@+draft/react=👍;+reply=%s TAGMSG #Ryfylke", id)
	c.expect(reactLine("👍", id, `;msgid=\S+ :Ricco!ab2c9b0a@mesh TAGMSG #Ryfylke$`))
	plain.expect(`^:Ricco!ab2c9b0a@mesh PRIVMSG #Ryfylke :\x01ACTION reacted 👍 to "hello"\x01$`)
	got := texts(t, h.d, 1)[0]
	if !isReaction(got, "👍", p.GetId()) || got.GetTo() != device.Broadcast || got.GetChannel() != 4 {
		t.Fatalf("sent %v", got)
	}
}

func TestReactToOwnDirectMessage(t *testing.T) {
	d := withNodes(newFake())
	d.AckTexts = true
	h := newHarness(t, d, nil)
	c := h.dial(t)
	c.registerCaps("echo-message message-tags")
	c.send("PRIVMSG AS02 :psst")
	id := c.expect(`^@msgid=(\S+) :Ricco!ab2c9b0a@mesh PRIVMSG AS02 :?psst$`)[1]
	c.expect(reactLine("✅", id, ` :AS02!1bf0411d@mesh TAGMSG Ricco$`))
	text := texts(t, h.d, 1)[0]

	c.send("@+draft/react=😂;+draft/reply=%s TAGMSG as02", id) // the older tag
	c.expect(reactLine("😂", id, `;msgid=\S+ :Ricco!ab2c9b0a@mesh TAGMSG AS02$`))
	got := texts(t, h.d, 2)[1]
	if !isReaction(got, "😂", text.GetId()) || got.GetTo() != arveNum || !got.GetWantAck() {
		t.Fatalf("sent %v", got)
	}
	c.expectNone(`TAGMSG|NOTICE`, 300*time.Millisecond) // a reaction gets no delivery mark
}

func TestReactWithoutEchoMessage(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.registerCaps("message-tags")
	other := h.dial(t)
	other.registerCaps("message-tags")
	p := rx(arveNum, 4, "hello")
	h.d.Inject(p)
	id := c.expect(`^@msgid=(\S+) :AS02!\S+ PRIVMSG #Ryfylke`)[1]
	other.expect(`PRIVMSG #Ryfylke`)
	c.send("@+draft/react=👍;+reply=%s TAGMSG #Ryfylke", id)
	other.expect(reactLine("👍", id, `;msgid=\S+ :Ricco!ab2c9b0a@mesh TAGMSG #Ryfylke$`))
	c.expectNone(`TAGMSG`, 200*time.Millisecond)
	texts(t, h.d, 1)
}

func TestReactionsInHistory(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.registerCaps("message-tags")
	h.d.Inject(rx(arveNum, 4, "hello"))
	id := c.expect(`^@msgid=(\S+) :AS02!\S+ PRIVMSG #Ryfylke`)[1]
	c.send("@+draft/react=👍;+reply=%s TAGMSG #Ryfylke", id)
	texts(t, h.d, 1)

	later := h.dial(t)
	later.registerCaps(allCaps)
	later.send("CHATHISTORY LATEST #Ryfylke * 10")
	later.expect(`;msgid=` + regexp.QuoteMeta(id) + `;time=\S+ :AS02!\S+ PRIVMSG #Ryfylke :?hello$`)
	later.expect(`^@\+draft/react=👍;\+draft/reply=` + regexp.QuoteMeta(id) + `;\+reply=` + regexp.QuoteMeta(id) +
		`;batch=\S+;msgid=\S+;time=\S+ :Ricco!ab2c9b0a@mesh TAGMSG #Ryfylke$`)

	plain := h.dial(t)
	plain.register("bar")
	plain.expect(`PRIVMSG #Ryfylke :?hello$`)
	plain.expect(`^:Ricco!ab2c9b0a@mesh PRIVMSG #Ryfylke :\x01ACTION reacted 👍 to "hello"\x01$`)
}

func TestReactionRefused(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.registerCaps("echo-message message-tags")
	h.d.Inject(rx(arveNum, 4, "hello"))
	id := c.expect(`^@msgid=(\S+) :AS02!\S+ PRIVMSG #Ryfylke`)[1]

	c.send("@+draft/react=👍;+reply=%s TAGMSG #LongFast", id) // another channel's
	c.expect(`^:ircmesh NOTICE Ricco :can't react to that message on #LongFast: it was sent somewhere else$`)
	c.send("@+draft/react=👍;+reply=nope TAGMSG #Ryfylke")
	c.expect(`^:ircmesh NOTICE Ricco :can't react to that message on #Ryfylke: ircmesh doesn't know which packet it came in$`)
	c.send("@+draft/react=👍;+reply=mx25ze8j-3 TAGMSG #Ryfylke") // an older ircmesh's
	c.expect(`NOTICE Ricco :can't react to that message on #Ryfylke: ircmesh doesn't know`)
	c.send("@+draft/react=👍 TAGMSG #Ryfylke")
	c.expect(`NOTICE Ricco :can't send a reaction without the message it reacts to`)
	c.send("@+draft/unreact=👍;+reply=%s TAGMSG #Ryfylke", id)
	c.expect(`NOTICE Ricco :can't take a reaction back: Meshtastic has no way to$`)
	c.send("@+draft/react=👍;+reply=%s TAGMSG &AllNodes", id)
	c.expect(` 404 Ricco &AllNodes :Cannot send to channel`)
	c.send("@+draft/react=👍;+reply=%s TAGMSG Ricco", id)
	c.expect(`NOTICE Ricco :can't send a reaction to your own node$`)
	c.send("@+draft/react=👍;+reply=%s TAGMSG", id)
	c.expect(` 411 Ricco :No recipient given \(TAGMSG\)$`)
	c.send("@+typing=active TAGMSG #Ryfylke")
	c.expectNone(`.`, 200*time.Millisecond)
	noTexts(t, h.d)

	h.d.Update(func() { h.d.RefuseDials = true })
	h.d.DropLink()
	c.expect(`mesh link down`)
	c.send("@+draft/react=👍;+reply=%s TAGMSG #Ryfylke", id)
	c.expect(`NOTICE Ricco :mesh link is down; reaction not sent$`)
}

// Some clients take any CLIENTTAGDENY with "*" to block reactions, even
// with draft/react exempted; without it every client tag is allowed.
func TestNoClientTagDeny(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), nil)
	c := h.dial(t)
	c.send("NICK foo")
	c.send("USER u 0 * :r")
	l := c.expect(`^:ircmesh 005 Ricco .*$`)[0]
	if regexp.MustCompile(`CLIENTTAGDENY`).MatchString(l) {
		t.Fatalf("005 has CLIENTTAGDENY: %s", l)
	}
}

func TestReactToMessagesNoLongerInHistory(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), func(c *Config) { c.History = 1 })
	c := h.dial(t)
	c.registerCaps("echo-message message-tags")
	first := rx(arveNum, 4, "first")
	h.d.Inject(first)
	id := c.expect(`^@msgid=(\S+) :AS02!\S+ PRIVMSG #Ryfylke :?first$`)[1]
	h.d.Inject(rx(arveNum, 4, "second")) // drops first from the history
	c.expect(`PRIVMSG #Ryfylke :?second$`)

	c.send("@+draft/react=👍;+reply=%s TAGMSG #Ryfylke", id)
	c.expect(reactLine("👍", id, `;msgid=\S+ :Ricco!ab2c9b0a@mesh TAGMSG #Ryfylke$`))
	if got := texts(t, h.d, 1)[0]; !isReaction(got, "👍", first.GetId()) || got.GetChannel() != 4 {
		t.Fatalf("sent %v", got)
	}

	old := "zz1-7.0000abcd" // from before a restart
	c.send("@+draft/react=🎉;+reply=%s TAGMSG AS02", old)
	c.expect(reactLine("🎉", old, `;msgid=\S+ :Ricco!ab2c9b0a@mesh TAGMSG AS02$`))
	if got := texts(t, h.d, 2)[1]; !isReaction(got, "🎉", 0xabcd) || got.GetTo() != arveNum {
		t.Fatalf("sent %v", got)
	}
}

func TestMsgidPacket(t *testing.T) {
	for id, want := range map[string]uint32{"mx25-1.1bf0411d": 0x1bf0411d, "mx25-1": 0, "mx25-1.00000000": 0, "a.1bf0411": 0, "a.1bf0411dd": 0, "a.zzzzzzzz": 0} {
		got, ok := msgidPacket(id)
		if got != want || ok != (want != 0) {
			t.Errorf("msgidPacket(%q) = %08x, %v; want %08x", id, got, ok, want)
		}
	}
}
