// Package mesh is the boundary between ircmesh and the rest of flokk:
// everything the IRC server needs from a Meshtastic node connection, in
// types ircmesh owns. Only the Meshtastic protobufs cross it from outside.
//
// ircmesh depends on this package and nothing else of flokk's; flokkmesh
// implements it with flokk's device client. Growing this package grows
// what a split-out ircmesh would need flokk to offer, so keep it small.
package mesh

import (
	"context"
	"errors"

	pb "buf.build/gen/go/meshtastic/protobufs/protocolbuffers/go/meshtastic"
)

// Broadcast is the node number that addresses every node on a channel.
const Broadcast = 0xffffffff

// Mesh is a connection to the node ircmesh serves. It reconnects by itself
// while Listen runs and reports that through the Events it was opened with.
type Mesh interface {
	// State is a copy of what the node has reported, current as of the
	// handshake and the latest Refresh.
	State() *NodeState
	// Listen calls fn with each message from the node until ctx ends, fn
	// fails, or the connection is lost for good.
	Listen(ctx context.Context, fn func(*pb.FromRadio) error) error
	// SendText sends text with packet id to node to on channel (to is
	// Broadcast for a channel message) and waits for the acknowledgement:
	// the recipient's for a direct message, the node hearing a neighbour
	// relay it for a channel message. See ErrNoAck and RoutingError.
	SendText(ctx context.Context, id uint32, text string, to, channel uint32) error
	// SendReaction reacts with emoji to the packet replyTo, as the
	// Meshtastic apps' tapbacks do. It is otherwise SendText.
	SendReaction(ctx context.Context, id uint32, emoji string, replyTo, to, channel uint32) error
	// Refresh re-reads the node's state.
	Refresh(ctx context.Context) error
	// SetFavorite marks node num as a favourite in the node DB, or stops
	// it being one.
	SetFavorite(ctx context.Context, num uint32, favorite bool) error
	// Traceroute traces the route to node to over at most hopLimit hops.
	Traceroute(ctx context.Context, to, hopLimit uint32) (*Route, error)
	Close() error
}

// Events are the callbacks a Mesh makes about its link to the node. Any of
// them may be nil.
type Events struct {
	Down     func(cause error) // the link dropped; the Mesh is reconnecting
	Up       func()            // the link is back after a Down
	Rebooted func()            // the node rebooted, so its state may have changed
}

// Open connects to the node and reports the link's changes to ev.
type Open func(ctx context.Context, ev Events) (Mesh, error)

// NodeState is the part of the node's state ircmesh uses.
type NodeState struct {
	Num      uint32                  // the node's own number
	Firmware string                  // its firmware version
	Nodes    map[uint32]*pb.NodeInfo // the node DB, the node itself included
	Channels [8]*pb.Channel
	LoRa     *pb.Config_LoRaConfig
}

// Self is the node's own entry in the node DB, or nil.
func (s *NodeState) Self() *pb.NodeInfo { return s.Nodes[s.Num] }

// Hop is a node on a traced route and the SNR it was heard with, when known.
type Hop struct {
	Num uint32
	SNR *float64
}

// Route is a traced route: Towards runs from this node to the target, Back
// from the target to this node (nil when the target did not report it).
type Route struct {
	Towards []Hop
	Back    []Hop
}

// ErrNoAck means a message went out but no acknowledgement arrived in time.
// For a channel message that only means no neighbour was heard relaying it.
var ErrNoAck = errors.New("no acknowledgement")

// RoutingError is the mesh answering a message with a routing error. The
// packet was transmitted; for a broadcast, MAX_RETRANSMIT means no neighbour
// was heard relaying it, though neighbours may still have received it.
type RoutingError struct {
	Reason pb.Routing_Error
	Err    error // the connection's own error, whose text Error keeps; may be nil
}

func (e *RoutingError) Error() string {
	if e.Err != nil {
		return e.Err.Error()
	}
	return "delivery failed: " + e.Reason.String()
}

func (e *RoutingError) Unwrap() error { return e.Err }
