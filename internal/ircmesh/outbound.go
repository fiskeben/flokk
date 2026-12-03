package ircmesh

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"flokk/internal/ircmesh/irc"
	"flokk/internal/ircmesh/mesh"
)

func init() {
	commands["PRIVMSG"] = (*Server).cmdPrivmsg
	commands["NOTICE"] = func(*Server, *client, irc.Message) {} // never sent to the mesh
}

// newPacketID is a random, non-zero packet id for a message ircmesh sends,
// chosen up front so replies and reactions to it can be recognised.
func newPacketID() uint32 {
	var b [4]byte
	for {
		rand.Read(b[:])
		if id := binary.BigEndian.Uint32(b[:]); id != 0 {
			return id
		}
	}
}

// sendJob is one IRC message on its way to the mesh.
type sendJob struct {
	to      uint32 // mesh.Broadcast for a channel
	channel int
	target  string // the IRC target, for notices
	parts   []string
	ids     []uint32 // packet ids, by part
	msgids  []string // IRC msgids, by part
	replyID uint32   // for a reaction (parts is its emoji): the packet id of the message reacted to
}

// what is what the job sends, for notices and the log.
func (j sendJob) what() string {
	if j.replyID != 0 {
		return "reaction"
	}
	return "message"
}

// The marks on direct messages: delivered (acked by the recipient) and not.
const (
	markDelivered = "✅"
	markFailed    = "❌"
)

// sendQueueLen is how many messages may wait for the radio.
const sendQueueLen = 64

// notice is a NOTICE from the server to the IRC user.
func (s *Server) notice(target, text string) irc.Message {
	return irc.Message{Prefix: serverName, Command: "NOTICE", Params: []string{target, text}}
}

func (s *Server) cmdPrivmsg(c *client, m irc.Message) {
	if len(m.Params) < 1 {
		c.queue(s.numeric(c, "411", "No recipient given (PRIVMSG)"))
		return
	}
	if len(m.Params) < 2 || m.Params[1] == "" {
		c.queue(s.numeric(c, "412", "No text to send"))
		return
	}
	target, text := m.Params[0], irc.ToUTF8(m.Params[1])
	me := s.selfNick()
	if cmd, arg, ok := irc.ParseCTCP(text); ok {
		switch cmd {
		case "ACTION":
			text = "* " + me + " " + arg
		case "VERSION":
			c.queue(s.notice(me, irc.CTCP("VERSION", "ircmesh "+s.cfg.Version)))
			return
		default:
			return
		}
	}
	text = strings.TrimSpace(irc.StripFormatting(text))
	text = encodeMentions(text, s.dir)
	if text == "" {
		return
	}
	job, ok := s.sendTarget(c, target, "message")
	if !ok {
		return
	}
	parts, err := splitText(text, maxTextBytes, maxParts)
	if err != nil {
		c.queue(s.notice(me, err.Error()+" — not sent"))
		return
	}
	if !s.canQueue(c, job) {
		return
	}
	job.parts = parts
	s.verbosef("%s: message to %s, %d %s", c.addr, job.target, len(parts), plural(len(parts), "part", "parts"))
	for _, p := range parts {
		id := newPacketID()
		s.recent.add(id, p)
		e := s.history.addEntry(histEntry{Key: job.key(), From: s.self, Packet: id, Text: p}, s.cfg.Now())
		job.ids, job.msgids = append(job.ids, id), append(job.msgids, e.ID)
		for _, other := range s.registered() {
			if other != c || c.caps[capEchoMessage] {
				s.deliver(other, e, "")
			}
		}
	}
	s.sendQ <- job
}

// sendTarget is a job sending to IRC target: a mesh channel or a node. It
// answers c and returns false when the target is none of those; what is
// what c sends. The caller holds s.mu.
func (s *Server) sendTarget(c *client, target, what string) (sendJob, bool) {
	if i, ok := s.findChannel(target); ok && i == favChan {
		c.queue(s.numeric(c, "404", favName, "Cannot send to channel (it lists the favourite nodes)"))
		return sendJob{}, false
	} else if ok && i == allChan {
		c.queue(s.numeric(c, "404", allName, "Cannot send to channel (it lists the nodes in the node DB)"))
		return sendJob{}, false
	}
	job := sendJob{to: mesh.Broadcast}
	if strings.HasPrefix(target, "#") {
		i, ok := s.channelIndex(target)
		if !ok {
			c.queue(s.numeric(c, "403", target, "No such channel"))
			return sendJob{}, false
		}
		job.channel, job.target = i, s.names[i]
		return job, true
	}
	num, ok := s.dir.lookup(target)
	switch {
	case !ok:
		c.queue(s.numeric(c, "401", target, "No such nick/channel"))
		return sendJob{}, false
	case num == s.self:
		c.queue(s.notice(s.selfNick(), "can't send a "+what+" to your own node"))
		return sendJob{}, false
	}
	job.to, job.target = num, s.dir.nick(num)
	return job, true
}

// canQueue reports whether job can wait for the radio, telling c why not.
// Only the PRIVMSG and TAGMSG handlers, under s.mu, add to the queue, so
// it has room until their send. The caller holds s.mu.
func (s *Server) canQueue(c *client, job sendJob) bool {
	switch {
	case s.sendQ == nil || !s.up:
		c.queue(s.notice(s.selfNick(), "mesh link is down; "+job.what()+" not sent"))
		return false
	case len(s.sendQ) == cap(s.sendQ):
		c.queue(s.notice(s.selfNick(), "too many messages waiting for the radio; "+job.what()+" not sent"))
		return false
	}
	return true
}

// key is the history key of the job's messages.
func (j sendJob) key() histKey {
	if j.to != mesh.Broadcast {
		return histKey{Channel: -1, Peer: j.to}
	}
	return histKey{Channel: j.channel}
}

// closing reports whether ctx was cancelled (the link is being torn down),
// as opposed to its own deadline passing.
func closing(ctx context.Context) bool { return errors.Is(ctx.Err(), context.Canceled) }

// sender sends queued messages to m one packet at a time, at least
// SendInterval apart, until ctx ends or q is closed. Each message waits for
// its ack in the background.
func (s *Server) sender(ctx context.Context, m mesh.Mesh, q <-chan sendJob) {
	var last time.Time
	for {
		var job sendJob
		select {
		case <-ctx.Done():
			return
		case j, ok := <-q:
			if !ok {
				return
			}
			job = j
		}
		s.mu.Lock()
		up := s.up
		if !up {
			s.toAll(s.notice(s.selfNick(), "mesh link is down; "+job.what()+" not sent"))
		}
		s.mu.Unlock()
		if !up {
			continue
		}
		for i, part := range job.parts {
			if wait := s.cfg.SendInterval - time.Since(last); wait > 0 {
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
			last = time.Now()
			id, msgid := job.ids[i], job.msgids[i]
			what := job.what()
			if s.debugging() {
				reply := ""
				if job.replyID != 0 {
					reply = fmt.Sprintf(" reply %08x emoji", job.replyID)
				}
				s.debugf("node <- from %s to %s ch %d TEXT_MESSAGE_APP id %08x%s %q", nodeID(s.self), nodeID(job.to), job.channel, id, reply, part)
			}
			// mark marks the line sent unless it is a reaction, which
			// clients show on another line. The caller holds s.mu.
			mark := func(emoji string, from uint32) {
				if job.replyID == 0 {
					s.setMark(job.key(), msgid, emoji, from)
				}
			}
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				ctx, cancel := context.WithTimeout(ctx, s.cfg.AckTimeout)
				defer cancel()
				send := func(to, channel uint32) error {
					if job.replyID != 0 {
						return m.SendReaction(ctx, id, part, job.replyID, to, channel)
					}
					return m.SendText(ctx, id, part, to, channel)
				}
				if job.to != mesh.Broadcast {
					err := send(job.to, 0)
					if err != nil && (errors.Is(err, context.Canceled) || closing(ctx)) {
						return
					}
					s.mu.Lock()
					defer s.mu.Unlock()
					if err != nil {
						s.verbosef("%s to %s (id %08x) not delivered: %v", what, job.target, id, err)
						s.toAll(s.notice(s.selfNick(), fmt.Sprintf("%s to %s not delivered (%v): %q", what, job.target, err, quote(resolveMentions(part, s.dir)))))
						mark(markFailed, s.self)
						return
					}
					s.verbosef("%s to %s (id %08x) delivered", what, job.target, id)
					mark(markDelivered, job.to)
					return
				}
				// A channel message is marked once the node hears a neighbour
				// relay it (the firmware's implicit ack): it reached the mesh.
				err := send(mesh.Broadcast, uint32(job.channel))
				if err != nil && (errors.Is(err, context.Canceled) || closing(ctx)) {
					return
				}
				s.mu.Lock()
				defer s.mu.Unlock()
				var reply *mesh.RoutingError
				isReply := errors.As(err, &reply)
				switch {
				case err == nil:
					s.verbosef("%s to %s (id %08x): relayed by a neighbour (implicit ack)", what, job.target, id)
					mark(markDelivered, s.self)
				case errors.Is(err, mesh.ErrNoAck), isReply && reply.Reason == pb.Routing_MAX_RETRANSMIT:
					// The packet went out; no neighbour was heard relaying
					// it. That is not a failure: neighbours may still have
					// received it without relaying (client_mute, for one).
					s.verbosef("%s to %s (id %08x): no relay heard", what, job.target, id)
				case isReply:
					// It went out; only the mesh's reply says delivery failed.
					s.verbosef("%s to %s (id %08x): NAK: %v", what, job.target, id, err)
					s.toChannel(job.channel, s.notice(job.target, err.Error()))
				default:
					s.verbosef("%s to %s (id %08x) not sent: %v", what, job.target, id, err)
					s.toChannel(job.channel, s.notice(job.target, "not sent: "+err.Error()))
				}
			}()
		}
	}
}
