package ircmesh

import (
	"strings"
	"testing"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
	"google.golang.org/protobuf/proto"

	"meshtastik/internal/device"
)

// metrics are device metrics as a WisMesh Tag reports them.
func metrics() *pb.DeviceMetrics {
	return &pb.DeviceMetrics{BatteryLevel: proto.Uint32(87), Voltage: proto.Float32(4.05), ChannelUtilization: proto.Float32(12.34),
		AirUtilTx: proto.Float32(1.8), UptimeSeconds: proto.Uint32(3*86400 + 4*3600 + 59)}
}

// telemetryPacket is node from's telemetry t, as the node sends its own
// to the API client.
func telemetryPacket(from uint32, t *pb.Telemetry) *pb.MeshPacket {
	b, _ := proto.Marshal(t)
	return &pb.MeshPacket{From: from, To: device.Broadcast, Id: device.NewPacketID(),
		PayloadVariant: &pb.MeshPacket_Decoded{Decoded: &pb.Data{Portnum: pb.PortNum_TELEMETRY_APP, Payload: b}}}
}

func deviceTelemetry(m *pb.DeviceMetrics) *pb.Telemetry {
	return &pb.Telemetry{Variant: &pb.Telemetry_DeviceMetrics{DeviceMetrics: m}}
}

func TestTelemetryReport(t *testing.T) {
	stats := &pb.LocalStats{UptimeSeconds: 600, ChannelUtilization: 5, AirUtilTx: 0.5, NumOnlineNodes: 41, NumTotalNodes: 120,
		NumPacketsRx: 900, NumPacketsRxBad: 12, NumPacketsTx: 80, NoiseFloor: -112}
	for _, tc := range []struct {
		name string
		m    *pb.DeviceMetrics
		ls   *pb.LocalStats
		want string
	}{
		{"device metrics", metrics(), nil,
			"battery 87% (4.05 V) · channel util 12.3% · air util tx 1.8% · uptime 3d 4h"},
		{"with local stats", metrics(), stats,
			"battery 87% (4.05 V) · channel util 12.3% · air util tx 1.8% · uptime 3d 4h · 41 of 120 nodes online · " +
				"packets rx 900 (12 bad) tx 80 · noise floor -112 dBm"},
		{"local stats only", nil, stats,
			"channel util 5.0% · air util tx 0.5% · uptime 10m · 41 of 120 nodes online · packets rx 900 (12 bad) tx 80 · noise floor -112 dBm"},
		{"external power", &pb.DeviceMetrics{BatteryLevel: proto.Uint32(101), Voltage: proto.Float32(0)}, nil, "external power"},
		{"missing fields left out", &pb.DeviceMetrics{AirUtilTx: proto.Float32(0), UptimeSeconds: proto.Uint32(7500)}, nil,
			"air util tx 0.0% · uptime 2h 5m"},
		{"voltage without level", &pb.DeviceMetrics{Voltage: proto.Float32(3.7)}, nil, "3.70 V"},
		{"no noise floor", nil, &pb.LocalStats{}, "channel util 0.0% · air util tx 0.0% · uptime 0m · 0 of 0 nodes online · packets rx 0 (0 bad) tx 0"},
		{"nothing", nil, nil, ""},
		{"empty metrics", &pb.DeviceMetrics{}, nil, ""},
	} {
		if got := telemetryReport(tc.m, tc.ls); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.name, got, tc.want)
		}
	}
}

func TestTelemetryPostedRegularly(t *testing.T) {
	h := newHarness(t, newFake(), func(c *Config) { c.Telemetry = 200 * time.Millisecond })
	c := h.dial(t)
	c.register("foo")
	c.expectNone(`NOTICE Ricco :node:`, 400*time.Millisecond) // nothing reported yet
	h.d.Inject(telemetryPacket(selfNum, deviceTelemetry(metrics())))
	c.expect(`^:ircmesh NOTICE Ricco :node: battery 87% \(4\.05 V\) · channel util 12\.3% · air util tx 1\.8% · uptime 3d 4h$`)
	c.expect(`^:ircmesh NOTICE Ricco :node: battery 87%`) // and again
}

func TestTelemetryOff(t *testing.T) {
	d := newFake()
	d.DeviceMetrics = metrics()
	h := newHarness(t, d, func(c *Config) { c.Telemetry = -1 })
	c := h.dial(t)
	c.register("foo")
	c.expectNone(`NOTICE Ricco :node:`, 500*time.Millisecond)
}

func TestTelemetryOfOtherNodesIgnored(t *testing.T) {
	h := newHarness(t, withNodes(newFake()), func(c *Config) { c.Telemetry = 100 * time.Millisecond })
	c := h.dial(t)
	c.register("foo")
	h.d.Inject(telemetryPacket(arveNum, deviceTelemetry(metrics())))
	c.expectNone(`NOTICE Ricco :node:`, 400*time.Millisecond)
}

func TestTelemetryInMotd(t *testing.T) {
	d := newFake()
	d.DeviceMetrics = &pb.DeviceMetrics{BatteryLevel: proto.Uint32(101)} // from the node DB until the node sends its own
	h := newHarness(t, d, nil)
	c := h.dial(t)
	c.send("NICK foo")
	c.send("USER u 0 * :r")
	c.expect(` 372 Ricco :- node: external power$`)
	c.expect(` 376 Ricco `)
	h.d.Inject(telemetryPacket(selfNum, &pb.Telemetry{Variant: &pb.Telemetry_LocalStats{LocalStats: &pb.LocalStats{
		NumOnlineNodes: 3, NumTotalNodes: 9, NoiseFloor: -110}}}))
	settle()
	c.send("MOTD")
	c.expect(` 375 Ricco `)
	c.expect(` 372 Ricco :- node: external power · 3 of 9 nodes online · packets rx 0 \(0 bad\) tx 0 · noise floor -110 dBm$`)
	c.expect(` 376 Ricco `)
}

func TestNoTelemetryNoMotdLine(t *testing.T) {
	h := newHarness(t, newFake(), nil)
	c := h.dial(t)
	c.send("NICK foo")
	c.send("USER u 0 * :r")
	c.expect(` 375 Ricco `)
	c.expect(` 372 Ricco :- node Ricco `)
	c.expect(` 372 Ricco :- firmware `)
	c.expect(` 376 Ricco `) // straight after
	if l := c.seen[len(c.seen)-2]; !strings.Contains(l, "firmware") {
		t.Fatalf("line before 376: %q", l)
	}
}

func TestStaleTelemetrySaysWhen(t *testing.T) {
	clk := &clock{}
	h := newHarness(t, newFake(), func(c *Config) { c.Now = clk.now })
	c := h.dial(t)
	c.register("foo")
	h.d.Inject(telemetryPacket(selfNum, deviceTelemetry(&pb.DeviceMetrics{BatteryLevel: proto.Uint32(50)})))
	settle()
	clk.advance(2 * time.Hour)
	c.send("MOTD")
	c.expect(` 372 Ricco :- node: battery 50% · reported 2h0m ago$`)
}
