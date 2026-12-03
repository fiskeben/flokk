package ircmesh

import (
	"fmt"
	"maps"
	"slices"

	"flokk/internal/ircmesh/irc"
	"flokk/internal/ircmesh/mesh"
)

// &AllNodes is a channel that exists only in ircmesh. Its members are every
// node in the node DB but the connected node and the ones it ignores, heard
// lately or not: a node joins when the node DB gains it (the node adds every
// node it hears from) and leaves when the node DB loses it. Nobody can talk
// there.

const (
	// allChan is the channel index of &AllNodes, after &Favorites.
	allChan = 9
	allName = "&AllNodes"
)

// isLocal reports whether channel index i is one of ircmesh's own channels
// rather than one of the node's.
func isLocal(i int) bool { return i == favChan || i == allChan }

// allTopic is &AllNodes' topic: how many nodes the node DB has and how many
// of them were heard lately. The caller holds s.mu.
func (s *Server) allTopic() string {
	heard := 0
	for num := range s.dbNodes {
		if t := s.lastHeard(num); !t.IsZero() && s.cfg.Now().Sub(t) <= s.cfg.Active {
			heard++
		}
	}
	return fmt.Sprintf("every node in the node DB · %d %s · %d heard in the last %s",
		len(s.dbNodes), plural(len(s.dbNodes), "node", "nodes"), heard, s.activeText())
}

// dbMembers is &AllNodes' members, sorted. The caller holds s.mu.
func (s *Server) dbMembers() []uint32 { return slices.Sorted(maps.Keys(s.dbNodes)) }

// sharesChannel reports whether node num is in a channel c is in, other
// than channel index except. The caller holds s.mu.
func (s *Server) sharesChannel(c *client, num uint32, except int) bool {
	for _, i := range s.nodeChannels(num) {
		if i != except && !c.parted[i] {
			return true
		}
	}
	return false
}

// leave tells the clients in channel index ch that node num left it: a PART
// for reason, or a QUIT for quit to a client it no longer shares a channel
// with, unless done says that client already saw it quit. num's memberships
// must already reflect that it left. The caller holds s.mu.
func (s *Server) leave(num uint32, ch int, reason, quit string, done map[*client]bool) {
	mask := s.dir.mask(num)
	name, ok := s.names[ch]
	if isLocal(ch) {
		name, ok = s.chanName(ch), true
	}
	for _, c := range s.registered() {
		switch {
		case c.parted[ch] || done[c]:
		case !s.sharesChannel(c, num, ch):
			if done != nil {
				done[c] = true
			}
			c.queue(irc.Message{Prefix: mask, Command: "QUIT", Params: []string{quit}})
		case ok:
			c.queue(irc.Message{Prefix: mask, Command: "PART", Params: []string{name, reason}})
		}
	}
}

// addDBNode records that the node DB has gained num, which the node was
// heard from, and tells the clients. The caller holds s.mu.
func (s *Server) addDBNode(num uint32) {
	if num == s.self || num == 0 || num == mesh.Broadcast || s.dbNodes[num] || s.ignored[num] {
		return
	}
	s.dbNodes[num] = true
	s.verbosef("%s joined %s (new in the node DB)", s.dir.nick(num), allName)
	s.toChannel(allChan, irc.Message{Prefix: s.dir.mask(num), Command: "JOIN", Params: []string{allName}})
	if s.favorites[num] {
		s.toChannel(allChan, irc.Message{Prefix: serverName, Command: "MODE", Params: []string{allName, "+v", s.dir.nick(num)}})
	}
	s.toChannel(allChan, irc.Message{Prefix: serverName, Command: "TOPIC", Params: []string{allName, s.allTopic()}})
}

// dbNodeChanges tells clients which nodes joined or left the node DB since
// old. The caller holds s.mu.
func (s *Server) dbNodeChanges(old map[uint32]bool) {
	changed := false
	for _, num := range slices.Sorted(maps.Keys(old)) {
		if !s.dbNodes[num] {
			changed = true
			s.verbosef("%s left %s (no longer in the node DB)", s.dir.nick(num), allName)
			s.leave(num, allChan, "no longer in the node DB", "no longer in the node DB", nil)
		}
	}
	for _, num := range s.dbMembers() {
		if !old[num] {
			changed = true
			s.verbosef("%s joined %s (new in the node DB)", s.dir.nick(num), allName)
			s.toChannel(allChan, irc.Message{Prefix: s.dir.mask(num), Command: "JOIN", Params: []string{allName}})
			if s.favorites[num] {
				s.toChannel(allChan, irc.Message{Prefix: serverName, Command: "MODE", Params: []string{allName, "+v", s.dir.nick(num)}})
			}
		}
	}
	if changed {
		s.toChannel(allChan, irc.Message{Prefix: serverName, Command: "TOPIC", Params: []string{allName, s.allTopic()}})
	}
}
