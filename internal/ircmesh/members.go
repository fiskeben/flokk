package ircmesh

import (
	"cmp"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
)

// counts reports the channel a packet shows its sender on: the channel
// whose key the node decoded it with, which the sender must hold. That
// holds for broadcasts and for direct packets encrypted with a channel key
// (rx_time is not required: a node without a clock leaves it 0).
// Undecoded packets carry only a channel hash; PKI-encrypted ones say
// nothing about the channels a node listens on.
func counts(p *pb.MeshPacket, self uint32) (ch int, ok bool) {
	if p.GetDecoded() == nil || p.GetPkiEncrypted() || p.GetFrom() == self || p.GetChannel() >= 8 {
		return 0, false
	}
	return int(p.GetChannel()), true
}

// nodeMembership is one node's channels and when it was last heard.
type nodeMembership struct {
	heard    time.Time
	channels map[int]bool
}

// membership is which nodes are in which channels. A node joins a channel
// when it is heard there. It stays in all of them while it is heard at
// all, and leaves all of them once it hasn't been heard for active: a node
// on a secondary channel is mostly heard on its primary one, where its
// periodic packets go.
type membership struct {
	active time.Duration
	nodes  map[uint32]*nodeMembership
}

// change is a membership that ended.
type change struct {
	Node    uint32
	Channel int
}

func newMembership(active time.Duration) *membership {
	return &membership{active: active, nodes: map[uint32]*nodeMembership{}}
}

// node is num's membership, created when missing.
func (m *membership) node(num uint32) *nodeMembership {
	n := m.nodes[num]
	if n == nil {
		n = &nodeMembership{channels: map[int]bool{}}
		m.nodes[num] = n
	}
	return n
}

// renew moves num's last-heard time to at, unless it is newer already.
func (n *nodeMembership) renew(at time.Time) {
	if at.After(n.heard) {
		n.heard = at
	}
}

// heard records hearing num on ch at, and reports whether that made it a
// member of ch.
func (m *membership) heard(num uint32, ch int, at time.Time) (joined bool) {
	n := m.node(num)
	n.renew(at)
	if n.channels[ch] {
		return false
	}
	n.channels[ch] = true
	return true
}

// expire ends the memberships of the nodes not heard within active of now.
func (m *membership) expire(now time.Time) []change {
	var out []change
	for num, n := range m.nodes {
		if now.Sub(n.heard) > m.active {
			delete(m.nodes, num)
			for ch := range n.channels {
				out = append(out, change{Node: num, Channel: ch})
			}
		}
	}
	slices.SortFunc(out, func(a, b change) int {
		return cmp.Or(cmp.Compare(a.Node, b.Node), cmp.Compare(a.Channel, b.Channel))
	})
	return out
}

// members is the nodes in ch, sorted.
func (m *membership) members(ch int) []uint32 {
	var out []uint32
	for num, n := range m.nodes {
		if n.channels[ch] {
			out = append(out, num)
		}
	}
	slices.Sort(out)
	return out
}

// channels is the channels num is a member of, sorted.
func (m *membership) channels(num uint32) []int {
	if n := m.nodes[num]; n != nil {
		return slices.Sorted(maps.Keys(n.channels))
	}
	return nil
}

// lastHeard is when num was last heard (zero if it is in no channel).
func (m *membership) lastHeard(num uint32) time.Time {
	if n := m.nodes[num]; n != nil {
		return n.heard
	}
	return time.Time{}
}

// seed takes what the node DB knows of each node heard within active of
// now: its last_heard, and the channel it was last heard on. That channel
// is left out when it is 0, which is also what an unset one reads as.
func (m *membership) seed(nodes map[uint32]*pb.NodeInfo, self uint32, now time.Time) {
	for _, num := range slices.Sorted(maps.Keys(nodes)) {
		n := nodes[num]
		if num == self || n.GetLastHeard() == 0 {
			continue
		}
		at := time.Unix(int64(n.GetLastHeard()), 0)
		if now.Sub(at) > m.active {
			continue
		}
		if ch := int(n.GetChannel()); ch > 0 && ch < 8 {
			m.node(num).channels[ch] = true
		}
		if mn := m.nodes[num]; mn != nil {
			mn.renew(at)
		}
	}
}

// shift moves every node's last-heard time forward by d, so time the
// server couldn't hear doesn't count against anyone.
func (m *membership) shift(d time.Duration) {
	for _, n := range m.nodes {
		n.heard = n.heard.Add(d)
	}
}

// dropChannel ends every membership of ch, without reporting them.
func (m *membership) dropChannel(ch int) {
	for num, n := range m.nodes {
		delete(n.channels, ch)
		if len(n.channels) == 0 {
			delete(m.nodes, num)
		}
	}
}

type membersFile struct {
	Version int            `json:"version"`
	Nodes   []nodeRecord   `json:"nodes,omitempty"`
	Members []memberRecord `json:"members,omitempty"` // version 1
}

type nodeRecord struct {
	Node     uint32    `json:"node"`
	Heard    time.Time `json:"heard"`
	Channels []int     `json:"channels"`
}

// memberRecord is a version 1 membership: one per node and channel, each
// with its own last-heard time.
type memberRecord struct {
	Node    uint32    `json:"node"`
	Channel int       `json:"channel"`
	Heard   time.Time `json:"heard"`
}

// load merges the memberships saved at path, keeping the newer time of a
// node known to both. A missing file is no memberships. Channel 0 of a
// version 1 file is left out: it may have come from the node DB's unset
// channel rather than from hearing the node there.
func (m *membership) load(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var f membersFile
	if err := json.Unmarshal(b, &f); err != nil {
		return err
	}
	for _, r := range f.Members {
		if r.Channel > 0 && r.Channel < 8 {
			m.node(r.Node).channels[r.Channel] = true
		}
	}
	for _, r := range f.Members {
		if n := m.nodes[r.Node]; n != nil {
			n.renew(r.Heard) // hearing it on channel 0 still counts
		}
	}
	for _, r := range f.Nodes {
		chans := slices.DeleteFunc(r.Channels, func(ch int) bool { return ch < 0 || ch >= 8 })
		if len(chans) == 0 {
			continue
		}
		n := m.node(r.Node)
		for _, ch := range chans {
			n.channels[ch] = true
		}
		n.renew(r.Heard)
	}
	return nil
}

// save writes the memberships to path, replacing it atomically.
func (m *membership) save(path string) error {
	f := membersFile{Version: 2, Nodes: []nodeRecord{}}
	for num, n := range m.nodes {
		f.Nodes = append(f.Nodes, nodeRecord{Node: num, Heard: n.heard.UTC(), Channels: slices.Sorted(maps.Keys(n.channels))})
	}
	slices.SortFunc(f.Nodes, func(a, b nodeRecord) int { return cmp.Compare(a.Node, b.Node) })
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".members-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path) // CreateTemp makes it 0600
}
