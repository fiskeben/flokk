// Package flokkmesh is flokk's side of the boundary with ircmesh: it
// implements mesh.Mesh with flokk's device client, translating flokk's
// types and errors into the ones ircmesh owns.
package flokkmesh

import (
	"context"
	"errors"
	"time"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"

	"flokk/internal/device"
	"flokk/internal/ircmesh/mesh"
	"flokk/internal/transport"
)

// Open connects to the node through dial with opts and reports the link's
// changes to ev. opts' reconnect and message callbacks are replaced.
func Open(ctx context.Context, dial transport.Dialer, opts device.Options, ev mesh.Events) (mesh.Mesh, error) {
	opts.OnReconnect = func(cause error, _ time.Duration) {
		if ev.Down != nil {
			ev.Down(cause)
		}
	}
	opts.OnReconnected = ev.Up
	opts.OnMessage = func(fr *pb.FromRadio) {
		if fr.GetRebooted() && ev.Rebooted != nil {
			ev.Rebooted()
		}
	}
	c, err := device.Open(ctx, dial, opts)
	if err != nil {
		return nil, err
	}
	return &conn{c: c}, nil
}

type conn struct{ c *device.Client }

func (m *conn) State() *mesh.NodeState {
	st := m.c.State()
	return &mesh.NodeState{
		Num:      st.MyInfo.GetMyNodeNum(),
		Firmware: st.Metadata.GetFirmwareVersion(),
		Nodes:    st.Nodes,
		Channels: st.Channels,
		LoRa:     st.Config.GetLora(),
	}
}

func (m *conn) Listen(ctx context.Context, fn func(*pb.FromRadio) error) error {
	return m.c.Listen(ctx, fn)
}

func (m *conn) SendText(ctx context.Context, id uint32, text string, to, channel uint32) error {
	return sendErr(m.c.SendTextID(ctx, id, text, to, channel, true))
}

func (m *conn) SendReaction(ctx context.Context, id uint32, emoji string, replyTo, to, channel uint32) error {
	return sendErr(m.c.SendReactionID(ctx, id, emoji, replyTo, to, channel, true))
}

func (m *conn) Refresh(ctx context.Context) error { return m.c.Refresh(ctx) }

func (m *conn) SetFavorite(ctx context.Context, num uint32, favorite bool) error {
	op := device.Unfavorite
	if favorite {
		op = device.Favorite
	}
	return m.c.EditNodeDB(ctx, op, num)
}

func (m *conn) Traceroute(ctx context.Context, to, hopLimit uint32) (*mesh.Route, error) {
	r, err := m.c.Traceroute(ctx, to, hopLimit)
	if err != nil {
		return nil, err
	}
	out := &mesh.Route{Towards: hops(r.Towards)}
	if r.Back != nil {
		out.Back = hops(r.Back)
	}
	return out, nil
}

func (m *conn) Close() error { return m.c.Close() }

func hops(in []device.Hop) []mesh.Hop {
	out := make([]mesh.Hop, len(in))
	for i, h := range in {
		out[i] = mesh.Hop{Num: h.Num, SNR: h.SNR}
	}
	return out
}

// sendErr maps the device's delivery errors to mesh's, keeping their text.
func sendErr(err error) error {
	var reply *device.RoutingReplyError
	switch {
	case err == nil:
		return nil
	case errors.As(err, &reply):
		return &mesh.RoutingError{Reason: reply.Reason, Err: err}
	case errors.Is(err, device.ErrNoAck):
		return noAck{err}
	}
	return err
}

// noAck is a device error that is also mesh.ErrNoAck.
type noAck struct{ err error }

func (e noAck) Error() string   { return e.err.Error() }
func (e noAck) Unwrap() []error { return []error{e.err, mesh.ErrNoAck} }
