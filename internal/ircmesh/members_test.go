package ircmesh

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
	"google.golang.org/protobuf/proto"

	"flokk/internal/device"
)

func pkt(from, to, ch uint32, rx bool) *pb.MeshPacket {
	p := &pb.MeshPacket{From: from, To: to, Channel: ch,
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TEXT_MESSAGE_APP, Payload: []byte("x")}}}
	if rx {
		p.RxTime = proto.Uint32(1700000000)
	}
	return p
}

func TestCountsPacketsDecodedWithAChannelKey(t *testing.T) {
	good := map[string]*pb.MeshPacket{
		"broadcast":       pkt(7, device.Broadcast, 4, true),
		"direct to self":  pkt(7, selfNum, 2, true),
		"direct to other": pkt(7, 9, 3, true),
	}
	for name, p := range good {
		if ch, ok := counts(p, selfNum); !ok || ch != int(p.GetChannel()) {
			t.Errorf("%s: %d %v", name, ch, ok)
		}
	}
	encrypted := &pb.MeshPacket{From: 7, To: device.Broadcast, Channel: 0x8b, RxTime: proto.Uint32(1),
		PayloadVariant: &pb.MeshPacket_Encrypted{Encrypted: []byte{1, 2}}}
	pki := pkt(7, selfNum, 0, true)
	pki.PkiEncrypted = true
	bad := map[string]*pb.MeshPacket{
		"encrypted": encrypted,
		"pki":       pki,
		"from self": pkt(selfNum, device.Broadcast, 0, true),
		"index 8+":  pkt(7, device.Broadcast, 8, true),
	}
	for name, p := range bad {
		if _, ok := counts(p, selfNum); ok {
			t.Errorf("%s counted", name)
		}
	}
}

func TestCountsWithoutRxTime(t *testing.T) {
	if ch, ok := counts(pkt(7, device.Broadcast, 2, false), selfNum); !ok || ch != 2 {
		t.Fatal("a node without a clock never counts", ch, ok)
	}
}

func TestHeardJoinsOnce(t *testing.T) {
	m := newMembership(24 * time.Hour)
	now := time.Now()
	if !m.heard(7, 4, now) || m.heard(7, 4, now.Add(time.Minute)) {
		t.Fatal("joined twice or never")
	}
	if !slices.Equal(m.members(4), []uint32{7}) || !slices.Equal(m.channels(7), []int{4}) {
		t.Fatal(m.members(4), m.channels(7))
	}
	if !m.lastHeard(7).Equal(now.Add(time.Minute)) {
		t.Fatal(m.lastHeard(7))
	}
}

func TestExpireWholeNode(t *testing.T) {
	m := newMembership(6 * time.Hour)
	t0 := time.Now()
	m.heard(7, 0, t0)
	m.heard(7, 4, t0)
	m.heard(7, 0, t0.Add(5*time.Hour)) // heard on channel 0 only
	if got := m.expire(t0.Add(10 * time.Hour)); len(got) != 0 {
		t.Fatal("left a channel while heard on another", got)
	}
	if got := m.expire(t0.Add(11*time.Hour + time.Second)); !slices.Equal(got, []change{{7, 0}, {7, 4}}) {
		t.Fatal(got)
	}
	if len(m.channels(7)) != 0 || !m.lastHeard(7).IsZero() {
		t.Fatal(m.channels(7), m.lastHeard(7))
	}
}

func TestSeed(t *testing.T) {
	m := newMembership(24 * time.Hour)
	now := time.Now()
	m.heard(10, 4, now.Add(-3*time.Hour))
	m.seed(map[uint32]*pb.NodeInfo{
		7:       {Num: 7, Channel: 4, LastHeard: uint32(now.Add(-time.Hour).Unix())},
		8:       {Num: 8, Channel: 4, LastHeard: uint32(now.Add(-30 * time.Hour).Unix())},
		9:       {Num: 9, LastHeard: uint32(now.Add(-time.Hour).Unix())},
		10:      {Num: 10, LastHeard: uint32(now.Add(-time.Hour).Unix())},
		selfNum: {Num: selfNum, Channel: 4, LastHeard: uint32(now.Unix())},
	}, selfNum, now)
	if !slices.Equal(m.members(4), []uint32{7, 10}) || len(m.members(0)) != 0 {
		t.Fatal("channel 0 in the node DB may be no channel at all", m.members(4), m.members(0))
	}
	if !m.lastHeard(10).Equal(time.Unix(now.Add(-time.Hour).Unix(), 0)) {
		t.Fatal("the node DB's newer last_heard was ignored", m.lastHeard(10))
	}
	m.heard(7, 4, now)
	m.seed(map[uint32]*pb.NodeInfo{7: {Num: 7, Channel: 4, LastHeard: uint32(now.Add(-time.Hour).Unix())}}, selfNum, now)
	if !m.lastHeard(7).Equal(now) {
		t.Fatal("seed moved a time backwards")
	}
}

func TestSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ircmesh", "members-ab2c9b0a.json")
	m := newMembership(24 * time.Hour)
	now := time.Now().Truncate(time.Second)
	m.heard(7, 0, now)
	m.heard(7, 4, now)
	m.heard(8, 4, now.Add(-time.Hour))
	if err := m.save(path); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatal(fi.Mode(), err)
	}
	n := newMembership(24 * time.Hour)
	if err := n.load(path); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(n.members(4), []uint32{7, 8}) || !slices.Equal(n.channels(7), []int{0, 4}) || !n.lastHeard(7).Equal(now) {
		t.Fatal(n.members(4), n.channels(7), n.lastHeard(7))
	}
	if err := newMembership(time.Hour).load(filepath.Join(t.TempDir(), "missing.json")); err != nil {
		t.Fatal("missing file:", err)
	}
}

func TestLoadVersion1(t *testing.T) {
	path := filepath.Join(t.TempDir(), "members.json")
	now := time.Now().UTC().Truncate(time.Second)
	v1 := `{"version":1,"members":[
		{"node":7,"channel":0,"heard":"` + now.Format(time.RFC3339) + `"},
		{"node":7,"channel":4,"heard":"` + now.Add(-time.Hour).Format(time.RFC3339) + `"},
		{"node":8,"channel":0,"heard":"` + now.Format(time.RFC3339) + `"}]}`
	if err := os.WriteFile(path, []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newMembership(24 * time.Hour)
	if err := m.load(path); err != nil {
		t.Fatal(err)
	}
	// channel 0 may have come from the node DB's unset channel: dropped
	if !slices.Equal(m.channels(7), []int{4}) || len(m.channels(8)) != 0 {
		t.Fatal(m.channels(7), m.channels(8))
	}
	if !m.lastHeard(7).Equal(now) {
		t.Fatal(m.lastHeard(7))
	}
}

func TestDropChannel(t *testing.T) {
	m := newMembership(24 * time.Hour)
	now := time.Now()
	m.heard(7, 4, now)
	m.heard(8, 4, now)
	m.heard(8, 0, now)
	m.dropChannel(4)
	if len(m.members(4)) != 0 || len(m.channels(7)) != 0 || !slices.Equal(m.channels(8), []int{0}) {
		t.Fatal(m.members(4), m.channels(7), m.channels(8))
	}
}
