# flokk proxy: share the daemon's node link over TCP (issue #1)

## Intent

A node takes one client per link: a second TCP client kicks the first off,
and BLE allows only one connection. So opening the Meshtastic iOS app
(TCP, port 4403) either knocks the daemon off the node or can't connect.
`flokk proxy` lets the phone share the daemon's node link with `flokk`
commands and ircmesh. Over a VPN such as Tailscale it also reaches the node
from away from home.

## Goals

- `flokk proxy` listens on TCP and gives each connection its own daemon
  session, so the iOS app works alongside `listen` and ircmesh.
- It works whoever hosts the daemon (a CLI-spawned daemon or ircmesh's
  in-process one), and starts a daemon if none answers.
- The phone finds the proxy on the LAN over Bonjour, as it finds a node.
- `host` and `host:4403` are the same target, so they share one hub.

## Non-goals

- No `--serve-tcp` flag on `daemon run`: it would only take effect when that
  process happened to host the daemon.
- No `fileInfo` or device-UI config in the handshake until the real app shows
  it needs them.
- No authentication. The node's own port 4403 has none either.

## Approaches

1. **Proxy as a daemon client (chosen).** It copies bytes between the TCP
   connection and a daemon session after the hello. It doesn't need to
   understand the protocol and works whoever hosts the daemon.
2. **TCP listener inside the daemon.** Rejected: it only works when the
   process with the flag wins the race to host the daemon.
3. **Protocol-aware proxy (decode and re-encode ToRadio/FromRadio).**
   Rejected: the daemon session already speaks the node's framed stream,
   so decoding again adds code and gains nothing.

## Design

### Command

`flokk proxy [--listen ADDR] [--backlog] [--no-mdns]`, plus the usual
connection selectors (`--port/--host/--ble/--device`, env, `flokk use`)
through `nodeconn.Resolve`.

- `--listen`: default `:4403`.
- `--backlog`: the first phone connection gets the hub's backlog. Off by
  default, so `listen` keeps it.
- `--no-mdns`: don't advertise over Bonjour.

It runs in the foreground until interrupted and logs connects and
disconnects.

### Raw daemon connection

`daemon.Connect` wraps the socket in a `transport.StreamConn`. Add a
lower-level `daemon.ConnectRaw(ctx, sock, h) (net.Conn, Reply, error)` that
returns the socket (reading through the buffered reader that holds any bytes
after the reply line). `Connect` is built on it. In `nodeconn`, add a
`DaemonDial` method that returns raw connections with the same
start-if-not-running and version-check behaviour as `Dialer`.

Per accepted TCP connection: open a raw daemon connection, then copy both
ways until either side closes, then close both. The daemon socket always
carries the framed stream, so serial and BLE nodes work for the phone too.

### Split handshake

The firmware (`PhoneAPI.cpp`) treats two `want_config_id` nonces
specially. `handshakeMessages` follows suit:

- `69420` (config only): everything except the other nodes' NodeInfo (own
  NodeInfo stays).
- `69421` (nodes only): own NodeInfo, the other nodes' NodeInfo, then
  `config_complete_id`.
- Any other nonce: everything, as today.

### TCP target normalization

Export `transport.tcpAddr` (as `transport.TCPAddr`) and apply it to the host
in `nodeconn.Choose`. That adds the default port and IPv6 brackets, so hubs
are keyed by one form.

### mDNS

Advertise `_meshtastic._tcp` on the listening port, matching the firmware.
The TXT records are `shortname` and `id` (`!xxxxxxxx`), plus
`pio_env=flokk-proxy`. At startup the proxy opens one daemon session to read
the node's state for these values, then closes it. The instance name says it
is the proxy, e.g. `flokk proxy - <long name> (<short name>)`, so it isn't
confused with the node advertising itself on the same LAN.

Library: `github.com/libp2p/zeroconf/v2` (pure Go; runs on macOS, Linux and
Windows, and alongside macOS's mDNSResponder). It is the maintained fork of
`grandcat/zeroconf`, which hasn't been released since 2019. When `--listen` names a
specific IP, advertise only on that interface. Loopback-only addresses
aren't advertised. mDNS doesn't cross Tailscale; away from home the host is
entered by hand.

### Security

Anyone who can reach the port has full control of the node, including
admin. The proxy only runs when started, listens on the address given, and
can stay off Bonjour with `--no-mdns`. The README says so.

## Testing

- Proxy over TCP against `fakedevice` through a daemon: a `device.Client`
  dialing the proxy completes the handshake and sends and receives
  packets, alongside a second daemon client.
- `handshakeMessages` for each nonce (contents and order).
- `Choose` normalization: `h`, `h:4403`, bare and bracketed IPv6.
- mDNS: unit-test the instance name and TXT values. Check manually with
  `dns-sd -B _meshtastic._tcp` and the iOS app.
- Manual: the iOS app against a real node, alongside `listen` and ircmesh.

## Left to the builder

- Where the proxy code lives (`internal/proxy` package vs. in `internal/cli`).
- Log wording, and the exact mDNS instance name format.
- Whether `ConnectRaw` replaces `Connect`'s internals or sits beside them.
