package proxy_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"flokk/internal/device"
	"flokk/internal/proxy"
)

func named(long, short string) *device.State {
	st := &device.State{MyInfo: &pb.MyNodeInfo{MyNodeNum: 42}, Nodes: map[uint32]*pb.NodeInfo{}}
	if long != "" || short != "" {
		st.Nodes[42] = &pb.NodeInfo{Num: 42, User: &pb.User{LongName: long, ShortName: short}}
	}
	return st
}

func TestInstanceNames(t *testing.T) {
	for _, c := range []struct{ long, short, want string }{
		{"Base", "BS", "flokk proxy - Base (BS)"},
		{"Base", "", "flokk proxy - Base"},
		{"", "BS", "flokk proxy - BS"},
		{"", "", "flokk proxy - !0000002a"},
	} {
		if got := proxy.Instance(named(c.long, c.short)); got != c.want {
			t.Errorf("Instance(%q, %q) = %q, want %q", c.long, c.short, got, c.want)
		}
	}
}

func TestInstanceTruncatesOnRuneBoundary(t *testing.T) {
	got := proxy.Instance(named(strings.Repeat("ø", 40), ""))
	if len(got) > 63 || !utf8.ValidString(got) || !strings.HasPrefix(got, "flokk proxy - ") {
		t.Fatalf("%q (%d bytes)", got, len(got))
	}
}

func TestTXT(t *testing.T) {
	want := []string{"shortname=BS", "id=!0000002a", "pio_env=flokk-proxy"}
	if got := proxy.TXT(named("Base", "BS")); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
}

func TestInterfaces(t *testing.T) {
	for _, host := range []string{"", "0.0.0.0", "::"} {
		if ifaces, ok, err := proxy.Interfaces(host); ifaces != nil || !ok || err != nil {
			t.Errorf("Interfaces(%q) = %v, %v, %v; want all", host, ifaces, ok, err)
		}
	}
	for _, host := range []string{"127.0.0.1", "::1", "localhost"} {
		if _, ok, err := proxy.Interfaces(host); ok || err != nil {
			t.Errorf("Interfaces(%q) = %v, %v; want not advertised", host, ok, err)
		}
	}
	if _, _, err := proxy.Interfaces("192.0.2.77"); err == nil {
		t.Error("an address no interface has should be an error")
	}
}
