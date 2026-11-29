package ircmesh

import (
	"cmp"
	"strings"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"meshtastik/internal/device"
	"meshtastik/internal/irc"
)

// An IRC client reacts to a message with TAGMSG <target>, tagged
// +draft/react=<emoji> and +reply=<msgid> (or the older +draft/reply). The
// reaction goes to the mesh as the Meshtastic apps' tapbacks do: a text
// message flagged as an emoji, replying to the packet the message came in
// or went out in, which its msgid ends in. Meshtastic can't take a reaction back, so +draft/unreact
// gets a notice.

// The server doesn't send CLIENTTAGDENY: without it clients take every
// client tag to be allowed and offer reacting, while some read
// "*,-draft/react" as blocking reactions.

// maxReactionBytes bounds a reaction; the apps send a single emoji.
const maxReactionBytes = 32

func init() {
	commands["TAGMSG"] = (*Server).cmdTagmsg
}

func (s *Server) cmdTagmsg(c *client, m irc.Message) {
	emoji, react := m.Tags["+draft/react"]
	_, unreact := m.Tags["+draft/unreact"]
	if !react && !unreact {
		return // typing notifications and the like: nowhere to send them
	}
	if len(m.Params) < 1 || m.Params[0] == "" {
		c.queue(s.numeric(c, "411", "No recipient given (TAGMSG)"))
		return
	}
	me := s.selfNick()
	if unreact {
		c.queue(s.notice(me, "can't take a reaction back: Meshtastic has no way to"))
		return
	}
	emoji = strings.TrimSpace(irc.StripFormatting(irc.ToUTF8(emoji)))
	msgid := cmp.Or(m.Tags["+reply"], m.Tags["+draft/reply"])
	switch {
	case emoji == "":
		return
	case msgid == "":
		c.queue(s.notice(me, "can't send a reaction without the message it reacts to (+reply)"))
		return
	case len(emoji) > maxReactionBytes:
		c.queue(s.notice(me, "reaction too long — not sent"))
		return
	}
	job, ok := s.sendTarget(c, m.Params[0], "reaction")
	if !ok {
		return
	}
	// The msgid names the packet even when the history has dropped the
	// line or is from an earlier run; a line still kept is checked to be
	// on the target.
	packet, ok := msgidPacket(msgid)
	if orig, kept := s.history.find(msgid); kept {
		if orig.Key != job.key() {
			c.queue(s.notice(me, "can't react to that message on "+job.target+": it was sent somewhere else"))
			return
		}
		packet, ok = orig.Packet, orig.Packet != 0
	}
	if !ok {
		c.queue(s.notice(me, "can't react to that message on "+job.target+": ircmesh doesn't know which packet it came in"))
		return
	}
	job.replyID = packet
	if !s.canQueue(c, job) {
		return
	}
	id := device.NewPacketID()
	lines, _ := renderText(&pb.Data{Payload: []byte(emoji), ReplyId: packet, Emoji: 1}, s.recent, s.dir)
	s.recent.add(id, emoji)
	e := s.history.addEntry(histEntry{Key: job.key(), From: s.self, Packet: id,
		Text: irc.CTCP("ACTION", strings.Join(lines, " ")), React: &reaction{Emoji: emoji, To: msgid}}, s.cfg.Now())
	job.parts, job.ids, job.msgids = []string{emoji}, []uint32{id}, []string{e.ID}
	s.verbosef("%s: reaction to %s", c.addr, job.target)
	for _, other := range s.registered() {
		if other != c || c.caps[capEchoMessage] {
			s.deliver(other, e, "")
		}
	}
	s.sendQ <- job
}
