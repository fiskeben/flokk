package ircmesh

import (
	"fmt"
	"strconv"
	"strings"

	"meshtastik/internal/device"
	"meshtastik/internal/irc"
)

// TRACE <nick> runs a Meshtastic traceroute to the node, as meshtastik
// traceroute does, and answers with NOTICEs from the server, one per
// direction, then 262 RPL_TRACEEND. NOTICEs show up in irssi, WeeChat and
// HexChat alike; the RFC's 200-209 trace numerics are shown unevenly, or
// only in the server window.

// defaultHopLimit is the traceroute hop limit when the node's LoRa config
// has none, as the firmware assumes.
const defaultHopLimit = 3

func init() {
	commands["TRACE"] = (*Server).cmdTrace
}

func (s *Server) cmdTrace(c *client, m irc.Message) {
	end := func() { c.queue(s.numeric(c, "262", serverName, s.cfg.Version, "End of TRACE")) }
	target := param(m, 0)
	if target == "" || irc.Fold(target) == irc.Fold(serverName) {
		end()
		return
	}
	num, ok := s.dir.lookup(target)
	if !ok {
		c.queue(s.numeric(c, "401", target, "No such nick/channel"))
		return
	}
	nick, me := s.dir.nick(num), s.selfNick()
	switch {
	case num == s.self:
		end()
		return
	case s.meshCtx == nil || !s.up:
		c.queue(s.notice(me, "can't trace the route to "+nick+": the mesh link is down"))
		end()
		return
	case s.tracing != 0:
		// the firmware rate-limits traceroutes, so a second one would wait
		c.queue(s.notice(me, fmt.Sprintf("can't trace the route to %s: the traceroute to %s is still waiting for an answer",
			nick, s.dir.nick(s.tracing))))
		end()
		return
	}
	hopLimit := s.lora.GetHopLimit()
	if hopLimit == 0 {
		hopLimit = defaultHopLimit
	}
	s.tracing = num
	s.verbosef("%s: traceroute to %s", c.addr, nick)
	s.debugf("node <- from %s to %s TRACEROUTE_APP hop limit %d", nodeID(s.self), nodeID(num), hopLimit)
	c.queue(s.notice(me, fmt.Sprintf("tracing the route to %s (up to %d hops); this can take a minute", nick, hopLimit)))
	mesh, ctx := s.mesh, s.meshCtx
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		r, err := mesh.Traceroute(ctx, num, hopLimit)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.tracing = 0
		nick, me := s.dir.nick(num), s.selfNick()
		switch {
		case err != nil && ctx.Err() != nil:
			s.verbosef("traceroute to %s: the mesh link went down", nick)
			c.queue(s.notice(me, "traceroute to "+nick+": the mesh link went down"))
		case err != nil:
			s.verbosef("traceroute to %s failed: %v", nick, err)
			c.queue(s.notice(me, fmt.Sprintf("traceroute to %s failed: %v", nick, err)))
		default:
			s.verbosef("traceroute to %s: %d hops there, %d back", nick, len(r.Towards)-1, max(len(r.Back)-1, 0))
			c.queue(s.notice(me, fmt.Sprintf("traceroute to %s: %s", nick, s.hopsText(r.Towards))))
			back := "not reported"
			if r.Back != nil {
				back = s.hopsText(r.Back)
			}
			c.queue(s.notice(me, "back: "+back))
		}
		end()
	}()
}

// hopsText is a traced route as "Ricco → 9b0a (6.25 dB) → AS02 (-3.5 dB)":
// each hop's nick, or its node ID when the server doesn't know it, with the
// SNR it heard the previous hop at. The caller holds s.mu.
func (s *Server) hopsText(hops []device.Hop) string {
	parts := make([]string, len(hops))
	for i, h := range hops {
		switch {
		case h.Num == device.Broadcast:
			parts[i] = "?" // a hop that didn't add itself to the route
		case s.dir.known(h.Num):
			parts[i] = s.dir.nick(h.Num)
		default:
			parts[i] = nodeID(h.Num)
		}
		if i > 0 && h.SNR != nil {
			parts[i] += " (" + snrText(*h.SNR) + " dB)"
		}
	}
	return strings.Join(parts, " → ")
}

// snrText formats an SNR in quarter dB steps as "6.25", "5.0".
func snrText(v float64) string {
	t := strconv.FormatFloat(v, 'f', -1, 64)
	if !strings.Contains(t, ".") {
		t += ".0"
	}
	return t
}
