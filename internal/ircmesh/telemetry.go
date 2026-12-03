package ircmesh

import (
	"context"
	"fmt"
	"strings"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
	"google.golang.org/protobuf/proto"

	"flokk/internal/ircmesh/irc"
)

// The connected node's own telemetry is posted to every client as a NOTICE
// from the server, which clients show in their server window. Firmware 2.8
// sends its device metrics to the API client every minute without being
// asked, and local stats less often, so the server keeps the latest of each
// and asks the node for nothing.

// staleAfter is how old the telemetry may be before a report says when the
// node sent it: a few of the node's one-minute reports.
const staleAfter = 5 * time.Minute

func init() {
	commands["MOTD"] = func(s *Server, c *client, _ irc.Message) { s.sendMotd(c) }
}

// selfTelemetry takes the node's own telemetry from a TELEMETRY_APP packet
// it sent. The caller holds s.mu.
func (s *Server) selfTelemetry(d *pb.Data) {
	var t pb.Telemetry
	if proto.Unmarshal(d.GetPayload(), &t) != nil {
		return
	}
	switch v := t.GetVariant().(type) {
	case *pb.Telemetry_DeviceMetrics:
		s.metrics, s.metricsAt = v.DeviceMetrics, s.cfg.Now()
	case *pb.Telemetry_LocalStats:
		s.stats, s.statsAt = v.LocalStats, s.cfg.Now()
	}
}

// telemetryLine is the report of the node's latest telemetry, or "" when
// the node hasn't sent any. The caller holds s.mu.
func (s *Server) telemetryLine() string {
	line := telemetryReport(s.metrics, s.stats)
	if line == "" {
		return ""
	}
	if age := s.cfg.Now().Sub(s.metricsAt); s.metrics != nil && age > staleAfter {
		line += " · reported " + ago(age)
	}
	return "node: " + line
}

// telemetryReport describes what the node reported, leaving out what it
// didn't: device metrics, then local stats when the firmware sent them.
// It is "" when there is nothing to describe.
func telemetryReport(m *pb.DeviceMetrics, ls *pb.LocalStats) string {
	var parts []string
	if m != nil {
		parts = deviceParts(m)
	}
	if ls != nil {
		if m == nil { // local stats carry these too
			parts = append(parts, fmt.Sprintf("channel util %.1f%%", ls.GetChannelUtilization()),
				fmt.Sprintf("air util tx %.1f%%", ls.GetAirUtilTx()),
				"uptime "+uptime(time.Duration(ls.GetUptimeSeconds())*time.Second))
		}
		parts = append(parts, fmt.Sprintf("%d of %d nodes online", ls.GetNumOnlineNodes(), ls.GetNumTotalNodes()),
			fmt.Sprintf("packets rx %d (%d bad) tx %d", ls.GetNumPacketsRx(), ls.GetNumPacketsRxBad(), ls.GetNumPacketsTx()))
		if nf := ls.GetNoiseFloor(); nf != 0 { // 0: not measured
			parts = append(parts, fmt.Sprintf("noise floor %d dBm", nf))
		}
	}
	return strings.Join(parts, " · ")
}

// deviceParts describes the device metrics m reports.
func deviceParts(m *pb.DeviceMetrics) []string {
	var parts []string
	switch {
	case m.BatteryLevel == nil:
	case m.GetBatteryLevel() > 100: // firmware's 101: on external power
		parts = append(parts, "external power")
	default:
		parts = append(parts, fmt.Sprintf("battery %d%%", m.GetBatteryLevel()))
	}
	if v := m.GetVoltage(); v > 0 {
		if len(parts) > 0 {
			parts[0] += fmt.Sprintf(" (%.2f V)", v)
		} else {
			parts = append(parts, fmt.Sprintf("%.2f V", v))
		}
	}
	if m.ChannelUtilization != nil {
		parts = append(parts, fmt.Sprintf("channel util %.1f%%", m.GetChannelUtilization()))
	}
	if m.AirUtilTx != nil {
		parts = append(parts, fmt.Sprintf("air util tx %.1f%%", m.GetAirUtilTx()))
	}
	if m.UptimeSeconds != nil {
		parts = append(parts, "uptime "+uptime(time.Duration(m.GetUptimeSeconds())*time.Second))
	}
	return parts
}

// uptime is d in days and hours, hours and minutes, or minutes.
func uptime(d time.Duration) string {
	h := int(d.Hours())
	switch {
	case h >= 24:
		return fmt.Sprintf("%dd %dh", h/24, h%24)
	case h > 0:
		return fmt.Sprintf("%dh %dm", h, int(d.Minutes())%60)
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}

// telemetryReporter posts the node's telemetry to every client each
// cfg.Telemetry until ctx ends.
func (s *Server) telemetryReporter(ctx context.Context) {
	t := time.NewTicker(s.cfg.Telemetry)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		if line := s.telemetryLine(); line != "" && s.up {
			s.toAll(s.notice(s.selfNick(), line))
		}
		s.mu.Unlock()
	}
}

// sendMotd sends the message of the day: the node, its firmware and its
// latest telemetry. The caller holds s.mu.
func (s *Server) sendMotd(c *client) {
	n := func(code string, params ...string) { c.queue(s.numeric(c, code, params...)) }
	n("375", "- "+serverName+" Message of the day -")
	n("372", fmt.Sprintf("- node %s (!%08x)", s.dir.realname(s.self), s.self))
	if s.firmware != "" {
		n("372", "- firmware "+s.firmware)
	}
	if line := s.telemetryLine(); line != "" {
		n("372", "- "+line)
	}
	n("376", "End of /MOTD command.")
}
