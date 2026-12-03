package ircmesh

import (
	"fmt"
	"strings"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"flokk/internal/ircmesh/irc"
	"flokk/internal/ircmesh/mesh"
)

// LogLevel is how much a Server writes to Config.Log.
type LogLevel int

const (
	// LogProblems logs starting up and problems: losing the node, failing
	// to save memberships, dropping a client that can't keep up.
	LogProblems LogLevel = iota
	// LogVerbose adds one line per event: clients coming and going, the
	// node link, messages sent and received (without their text) and
	// nodes joining and leaving channels.
	LogVerbose
	// LogDebug adds every IRC line to and from each client and every
	// packet to and from the node, message text included.
	LogDebug
)

func (s *Server) logf(format string, args ...any) {
	line := fmt.Sprintf("%s "+format+"\n", append([]any{time.Now().Format(time.DateTime)}, args...)...)
	s.logMu.Lock()
	defer s.logMu.Unlock()
	fmt.Fprint(s.cfg.Log, line)
}

// verbosef logs an event with LogVerbose and up.
func (s *Server) verbosef(format string, args ...any) {
	if s.cfg.Level >= LogVerbose {
		s.logf(format, args...)
	}
}

// debugf logs with LogDebug.
func (s *Server) debugf(format string, args ...any) {
	if s.cfg.Level >= LogDebug {
		s.logf(format, args...)
	}
}

// debugging reports whether debug lines are logged, so callers can skip
// building them.
func (s *Server) debugging() bool { return s.cfg.Level >= LogDebug }

// logLine is a line read from a client as debug output shows it: PASS
// arguments are masked.
func logLine(line string, m irc.Message) string {
	if strings.EqualFold(m.Command, "PASS") {
		m.Params = []string{"****"}
		return m.String()
	}
	return line
}

// nodeID is num as the apps write it.
func nodeID(num uint32) string {
	if num == mesh.Broadcast {
		return "^all"
	}
	return fmt.Sprintf("!%08x", num)
}

// describePacket is p for debug output: sender, recipient, channel, port,
// id, hops and, for text, the text.
func describePacket(p *pb.MeshPacket) string {
	var b strings.Builder
	fmt.Fprintf(&b, "from %s to %s ch %d", nodeID(p.GetFrom()), nodeID(p.GetTo()), p.GetChannel())
	d := p.GetDecoded()
	if d == nil {
		b.WriteString(" encrypted")
	} else {
		fmt.Fprintf(&b, " %s", d.GetPortnum())
	}
	fmt.Fprintf(&b, " id %08x", p.GetId())
	if hs := p.GetHopStart(); hs != 0 && hs >= p.GetHopLimit() {
		fmt.Fprintf(&b, " hops %d", hs-p.GetHopLimit())
	}
	if p.GetPkiEncrypted() {
		b.WriteString(" pki")
	}
	if r := d.GetReplyId(); r != 0 {
		fmt.Fprintf(&b, " reply %08x", r)
	}
	if d.GetEmoji() != 0 {
		b.WriteString(" emoji")
	}
	if d.GetPortnum() == pb.PortNum_TEXT_MESSAGE_APP {
		fmt.Fprintf(&b, " %q", d.GetPayload())
	}
	return b.String()
}

// plural is one when n is 1, else many.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
