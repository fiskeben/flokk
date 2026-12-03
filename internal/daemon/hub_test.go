package daemon

import (
	"fmt"
	"slices"
	"testing"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"flokk/internal/configpath"
	"flokk/internal/device"
)

func handshakeState() *device.State {
	st := &device.State{
		MyInfo:   &pb.MyNodeInfo{MyNodeNum: 1},
		Metadata: &pb.DeviceMetadata{FirmwareVersion: "2.7.0"},
		Nodes: map[uint32]*pb.NodeInfo{
			3: {Num: 3}, 1: {Num: 1}, 2: {Num: 2},
		},
		Config: &pb.LocalConfig{Lora: &pb.Config_LoRaConfig{Region: pb.Config_LoRaConfig_EU_868}},
		ModuleConfig: &pb.LocalModuleConfig{
			Mqtt: &pb.ModuleConfig_MQTTConfig{Enabled: true},
		},
	}
	st.Channels[0] = &pb.Channel{Role: pb.Channel_PRIMARY}
	return st
}

// kinds names each message, with the node number for node infos and the
// nonce for the completion.
func kinds(ms []*pb.FromRadio) []string {
	var out []string
	for _, m := range ms {
		switch v := m.PayloadVariant.(type) {
		case *pb.FromRadio_MyInfo:
			out = append(out, "my_info")
		case *pb.FromRadio_Metadata:
			out = append(out, "metadata")
		case *pb.FromRadio_NodeInfo:
			out = append(out, fmt.Sprintf("node_info(%d)", v.NodeInfo.GetNum()))
		case *pb.FromRadio_Config:
			out = append(out, "config")
		case *pb.FromRadio_ModuleConfig:
			out = append(out, "module_config")
		case *pb.FromRadio_Channel:
			out = append(out, "channel")
		case *pb.FromRadio_ConfigCompleteId:
			out = append(out, fmt.Sprintf("config_complete_id(%d)", v.ConfigCompleteId))
		default:
			out = append(out, fmt.Sprintf("%T", v))
		}
	}
	return out
}

// want builds the expected sequence: my_info, metadata, the given nodes,
// every config and module config section, the channel, the completion.
func want(st *device.State, nodes []uint32, nonce uint32) []string {
	out := []string{"my_info", "metadata"}
	for _, n := range nodes {
		out = append(out, fmt.Sprintf("node_info(%d)", n))
	}
	for range configpath.ConfigSections(st.Config) {
		out = append(out, "config")
	}
	for range configpath.ModuleSections(st.ModuleConfig) {
		out = append(out, "module_config")
	}
	return append(out, "channel", fmt.Sprintf("config_complete_id(%d)", nonce))
}

func TestHandshakeFull(t *testing.T) {
	st := handshakeState()
	got, exp := kinds(handshakeMessages(st, 7)), want(st, []uint32{1, 2, 3}, 7)
	if !slices.Equal(got, exp) {
		t.Fatalf("got  %v\nwant %v", got, exp)
	}
}

func TestHandshakeOnlyConfig(t *testing.T) {
	st := handshakeState()
	got, exp := kinds(handshakeMessages(st, 69420)), want(st, []uint32{1}, 69420)
	if !slices.Equal(got, exp) {
		t.Fatalf("got  %v\nwant %v", got, exp)
	}
}

func TestHandshakeOnlyNodes(t *testing.T) {
	got := kinds(handshakeMessages(handshakeState(), 69421))
	exp := []string{"node_info(1)", "node_info(2)", "node_info(3)", "config_complete_id(69421)"}
	if !slices.Equal(got, exp) {
		t.Fatalf("got  %v\nwant %v", got, exp)
	}
}
