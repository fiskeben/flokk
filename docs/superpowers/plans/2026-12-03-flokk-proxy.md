# flokk proxy Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `flokk proxy` serves the daemon's node link on TCP (port 4403) and advertises it over Bonjour, so the Meshtastic iOS app shares the node with `flokk` commands and ircmesh.

**Architecture:** A new `internal/proxy` package accepts TCP connections and copies bytes between each one and a raw daemon session (after the JSON hello, the session is the node's framed ToRadio/FromRadio stream). `daemon.ConnectRaw` and `nodeconn.DaemonDial.RawDialer` provide those sessions. The daemon's handshake learns the firmware's split-handshake nonces, `nodeconn.Choose` normalizes TCP targets, and `internal/proxy/mdns.go` advertises `_meshtastic._tcp`. `internal/cli/proxy.go` wires it all into a command.

**Tech Stack:** Go 1.27, cobra, Meshtastic protobufs, `github.com/libp2p/zeroconf/v2` v2.2.0.

**Spec:** `docs/superpowers/specs/2026-12-03-flokk-proxy-design.md`

## Global Constraints

- Default listen address: `:4403`.
- Split-handshake nonces: `69420` = config only (no other nodes' NodeInfo; own NodeInfo stays), `69421` = own NodeInfo, the other nodes' NodeInfo, `config_complete_id`.
- mDNS service `_meshtastic._tcp`, domain `local.`, TXT `shortname=<short>`, `id=!xxxxxxxx`, `pio_env=flokk-proxy`.
- Instance name: `flokk proxy - <node label>`, at most 63 bytes (DNS-SD limit), truncated on a rune boundary.
- mDNS on by default; `--no-mdns` disables it. Loopback listen addresses are never advertised.
- `--backlog` off by default.
- The proxy needs the daemon: refuse with `--no-daemon` / `FLOKK_NO_DAEMON`.
- Work on a branch, not `main`. `main` has unrelated uncommitted ircmesh changes: don't stage them.
- Commits end with the session's attribution lines.

## Review Focus

1. **Phone disconnects abruptly** (app killed, Wi-Fi lost): the daemon session must be released so the hub's client count drops and idle exit still works. Test: Task 4, `TestPhoneDisconnectFreesTheSession`.
2. **Node drops or reboots while the phone is connected:** the daemon closes the session, and the proxy must close the phone's TCP connection so the app reconnects instead of hanging. Test: Task 4, `TestNodeDropReachesThePhone`.
3. **No daemon running when the phone connects:** each connection starts one through `DaemonDial.Start`, as CLI commands do. A failed dial must close the phone's connection and log why, not leave it hanging. Test: Task 4, `TestDialFailureClosesThePhone`.
4. **Long or non-ASCII node names in the Bonjour name:** instance names over 63 bytes break registration. Truncate without splitting a UTF-8 rune. Test: Task 5, `TestInstanceTruncatesOnRuneBoundary`.
5. **Ctrl-C with phones connected:** Serve returns promptly, closes every phone connection and daemon session, and the Bonjour advert is withdrawn. Test: Task 4, `TestServeStopsOnCancel`.

---

### Task 1: Normalize TCP targets in `nodeconn.Choose`

**Files:**
- Modify: `internal/transport/tcp.go` (rename `tcpAddr` → exported `TCPAddr`, update the call in `DialTCP`)
- Modify: `internal/transport/tcp_test.go` (use `TCPAddr`)
- Modify: `internal/nodeconn/nodeconn.go` (`Choose`, `Host` case)
- Test: `internal/nodeconn/nodeconn_test.go`

**Interfaces:**
- Produces: `transport.TCPAddr(addr string) string`. `Choose` returns the normalized address for `--host`.

- [ ] **Step 1: Write the failing test.** Change the existing `TestChoose` host assertion to expect `"10.0.0.2:4403"`, and add `TestChooseNormalizesTCP`:

```go
func TestChooseNormalizesTCP(t *testing.T) {
	none := func() ([]transport.SerialCandidate, error) { return nil, nil }
	for in, want := range map[string]string{
		"h": "h:4403", "h:4403": "h:4403", "h:1234": "h:1234",
		"fe80::1": "[fe80::1]:4403", "[fe80::1]": "[fe80::1]:4403", "[fe80::1]:99": "[fe80::1]:99",
	} {
		if _, got, err := Choose(Flags{Host: in}, none); err != nil || got != want {
			t.Errorf("Choose(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}
```

- [ ] **Step 2: Run** `go test ./internal/nodeconn/ -run TestChoose`. Expected: FAIL (`"h"` returned unchanged).
- [ ] **Step 3: Implement.** Rename `tcpAddr` to `TCPAddr` (keep the doc comment, adjusted) and return `transport.KindTCP, transport.TCPAddr(f.Host), nil` from `Choose`.
- [ ] **Step 4: Run** `go test ./internal/transport/ ./internal/nodeconn/ ./internal/daemon/ ./internal/cli/`. Expected: PASS. If a CLI test asserts a bare host in output (for example `daemon status`), update it to the normalized form.
- [ ] **Step 5: Commit** `fix(nodeconn): normalize TCP targets so host and host:4403 share one link (#1)`.

### Task 2: Split handshake nonces

**Files:**
- Modify: `internal/daemon/hub.go` (`handshakeMessages`, plus two constants)
- Create: `internal/daemon/hub_test.go` (`package daemon`; internal test because `handshakeMessages` is unexported)

**Interfaces:**
- Produces: `const nonceOnlyConfig uint32 = 69420`, `const nonceOnlyNodes uint32 = 69421` in `hub.go`. The signature of `handshakeMessages(st *device.State, nonce uint32) []*pb.FromRadio` is unchanged.

- [ ] **Step 1: Write the failing tests.** Build a `*device.State` with MyInfo (num 1), Metadata, Nodes {1, 2, 3}, a LoRa config, one module config and one channel. Add a helper `kinds(ms []*pb.FromRadio) []string` that returns each message's oneof name (`fakedevice.OneofName(m)` works on the `FromRadio`), plus node nums for NodeInfo.
  - `TestHandshakeFull`: nonce 7 gives `my_info, metadata, node_info(1), node_info(2), node_info(3), config…, module_config…, channel, config_complete_id(7)`: today's output, pinned.
  - `TestHandshakeOnlyConfig`: nonce 69420 gives the same minus `node_info(2)` and `node_info(3)`. `node_info(1)` stays and the last message is `config_complete_id == 69420`.
  - `TestHandshakeOnlyNodes`: nonce 69421 gives exactly `node_info(1), node_info(2), node_info(3), config_complete_id(69421)`.
- [ ] **Step 2: Run** `go test ./internal/daemon/ -run TestHandshake`. Expected: OnlyConfig and OnlyNodes FAIL.
- [ ] **Step 3: Implement** in `handshakeMessages`. With `nonceOnlyNodes`, emit only the sorted NodeInfos and the completion ID. With `nonceOnlyConfig`, emit only `self`'s NodeInfo in the node section. Keep the existing order otherwise. Add a comment citing firmware `PhoneAPI.cpp`.
- [ ] **Step 4: Run** `go test ./internal/daemon/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(daemon): honour the split-handshake nonces 69420 and 69421 (#1)`.

### Task 3: Raw daemon connections

**Files:**
- Modify: `internal/daemon/client.go` (add `ConnectRaw`; `Connect` wraps it)
- Modify: `internal/nodeconn/nodeconn.go` (add `RawDialer`; share the start/version logic with `Dialer`)
- Test: `internal/nodeconn/nodeconn_test.go`

**Interfaces:**
- Produces:
  - `func daemon.ConnectRaw(ctx context.Context, sock string, h Hello) (net.Conn, Reply, error)`: sets `h.Op = OpConnect` and returns a `net.Conn` whose `Read` goes through the buffered reader (the existing `readerConn`), so no bytes after the reply line are lost.
  - `func (d DaemonDial) RawDialer(f Flags, backlog bool, timeout time.Duration) (func(context.Context) (net.Conn, error), error)`: same target resolution (`Choose`), hello, start-if-not-running and `OnVersion` as `Dialer`.
  - `Connect` keeps its signature and behaviour (it validates `r.Kind` and wraps the conn in `transport.NewStreamConn`).

- [ ] **Step 1: Write the failing test** `TestRawDialerCarriesTheFramedStream`. Use the existing `serve(t, sock, "v", d)` helper and `dd := DaemonDial{Socket: sock, Version: "v"}`, then `dial, _ := dd.RawDialer(Flags{Host: "fake"}, false, 5*time.Second)` and `conn, _ := dial(ctx)`. Wrap it with `transport.NewStreamConn(conn, transport.KindTCP, nil)` and `device.Open` over a dialer that returns it. Assert `c.State().Self().GetUser().GetLongName() == "Test Node"`. Add `TestRawDialerStartsWhenNotRunning`, mirroring `TestDaemonDialStartsWhenNotRunning` with `starts == 1`.
- [ ] **Step 2: Run** `go test ./internal/nodeconn/ -run RawDialer`. Expected: FAIL (`RawDialer` undefined).
- [ ] **Step 3: Implement** `ConnectRaw`, and make `Connect` call it. In `DaemonDial`, factor the shared hello/start/version code into an unexported `connect(ctx, h daemon.Hello) (net.Conn, daemon.Reply, error)` used by both dialers.
- [ ] **Step 4: Run** `go test ./internal/daemon/ ./internal/nodeconn/ ./internal/cli/`. Expected: PASS. ircmesh still compiles: `go build ./...`.
- [ ] **Step 5: Commit** `feat(daemon): raw daemon sessions for byte-level clients (#1)`.

### Task 4: `internal/proxy`: relay TCP connections to daemon sessions

**Files:**
- Create: `internal/proxy/proxy.go`
- Test: `internal/proxy/proxy_test.go` (`package proxy_test`)

**Interfaces:**
- Consumes: `nodeconn.DaemonDial.RawDialer` (Task 3).
- Produces:

```go
// Server relays each accepted connection to its own daemon session.
type Server struct {
	Dial func(ctx context.Context) (net.Conn, error) // one daemon session per phone connection
	Logf func(format string, args ...any)            // nil: no logging
}
// Serve accepts on ln until ctx ends, then closes ln and every open
// connection (both sides), waits for the relays and returns nil. An Accept
// error other than the shutdown returns that error.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error
```

Per connection: log `"%s connected"` with the remote address, then `Dial`. On error, log it and close the phone connection. Otherwise copy both ways with `io.Copy`. When either direction ends, close both conns, then log `"%s disconnected"`.

- [ ] **Step 1: Write the test harness and failing tests.** The harness starts a `daemon.Server` on a temp socket with `fakedevice` (as in `internal/daemon/daemon_test.go`'s `start`; `DeviceOptions` sets `ReconnectDelay = 10ms`), plus a `proxy.Server` whose `Dial` comes from `nodeconn.DaemonDial{Socket: sock, Version: "test"}.RawDialer(nodeconn.Flags{Host: "fake"}, false, 5*time.Second)`, listening on `127.0.0.1:0`. `phone(t)` opens a `device.Client` with the dialer `func(ctx) { return transport.DialTCP(ctx, ln.Addr().String(), nil) }` and `ReconnectDelay: 10ms`.
  - `TestPhoneSharesTheDaemonLink`: a phone plus a direct daemon client (`daemon.Connect` dialer). `d.Dials() == 1`, and the phone's state has long name `"Test Node"`. `d.Inject(text("hi"))` reaches both. `phone.SendText(ctx, "from phone", device.Broadcast, 0, false)` appears in `d.Texts()`, and the direct client receives the echo `"from phone"`.
  - `TestPhoneDisconnectFreesTheSession`: open a phone and close it. Poll `daemon.Request(ctx, sock, daemon.Hello{Op: daemon.OpStatus})` until `Links[0].Clients == 0` (within 3s).
  - `TestNodeDropReachesThePhone`: open a phone, then `d.DropLink()`. Next, `d.Inject(text("after"))` (retry until it arrives, within 3s) and the phone receives `"after"`. `d.Dials() == 2`.
  - `TestDialFailureClosesThePhone`: `Server{Dial: func(context.Context) (net.Conn, error) { return nil, errors.New("boom") }, Logf: collect}`. A raw `net.Dial` to the listener reads `io.EOF` within 1s, and the log contains `"boom"`.
  - `TestServeStopsOnCancel`: open a raw TCP conn to the proxy, then cancel the ctx. Serve returns nil within 1s and the raw conn reads `io.EOF`.
- [ ] **Step 2: Run** `go test ./internal/proxy/`. Expected: FAIL (package missing).
- [ ] **Step 3: Implement** `proxy.go`. Track open conns under a mutex so shutdown can close them, and use a `sync.WaitGroup` for the relays.
- [ ] **Step 4: Run** `go test -race ./internal/proxy/`. Expected: PASS.
- [ ] **Step 5: Commit** `feat(proxy): relay TCP clients to daemon sessions (#1)`.

### Task 5: mDNS advertisement helpers

**Files:**
- Create: `internal/proxy/mdns.go`
- Test: `internal/proxy/mdns_test.go`
- Modify: `go.mod`, `go.sum` (`go get github.com/libp2p/zeroconf/v2@v2.2.0`)

**Interfaces:**
- Produces:

```go
const ServiceType = "_meshtastic._tcp"
// Instance is "flokk proxy - <Long (SHORT)>" (long only, short only, or
// !xxxxxxxx when unnamed), cut to 63 bytes on a rune boundary.
func Instance(st *device.State) string
// TXT is the firmware's records: shortname=, id=!xxxxxxxx, pio_env=flokk-proxy.
func TXT(st *device.State) []string
// Interfaces picks where to advertise for a listen host: "" or unspecified:
// all (nil, true); loopback: (nil, false); a specific IP: the interface that
// has it, or an error if none does. A hostname is resolved first.
func Interfaces(host string) ([]net.Interface, bool, error)
// Advertise registers the service in domain "local." and returns its stop func.
func Advertise(instance string, port int, txt []string, ifaces []net.Interface) (stop func(), err error)
```

- [ ] **Step 1: Write the failing tests.**
  - `TestInstanceNames`: `{Long:"Base", Short:"BS"}` gives `"flokk proxy - Base (BS)"`, long only gives `"flokk proxy - Base"`, and no user gives `"flokk proxy - !0000002a"` (node num 42).
  - `TestInstanceTruncatesOnRuneBoundary`: a long name of 40 `"ø"` gives `len(got) <= 63`, `utf8.ValidString(got)`, and the `"flokk proxy - "` prefix.
  - `TestTXT`: short name `"BS"`, num 42 gives `[]string{"shortname=BS", "id=!0000002a", "pio_env=flokk-proxy"}`.
  - `TestInterfaces`: `""` and `"0.0.0.0"` and `"::"` give `(nil, true, nil)`, `"127.0.0.1"` and `"::1"` give `(_, false, nil)`, and `"192.0.2.77"` (TEST-NET, not assigned) gives an error.
  - Advertise is not unit-tested (multicast is unreliable in CI). It is checked manually in Task 6.
- [ ] **Step 2: Run** `go test ./internal/proxy/ -run 'Instance|TXT|Interfaces'`. Expected: FAIL (undefined).
- [ ] **Step 3: Implement.** `Advertise` calls `zeroconf.Register(instance, ServiceType, "local.", port, txt, ifaces)` and returns `srv.Shutdown`.
- [ ] **Step 4: Run** `go test ./internal/proxy/ && go build ./... && GOOS=windows go build ./... && GOOS=linux go build ./...`. Expected: PASS on all three.
- [ ] **Step 5: Commit** `feat(proxy): Bonjour advertisement matching the firmware's (#1)`.

### Task 6: `flokk proxy` command and docs

**Files:**
- Create: `internal/cli/proxy.go`
- Modify: `internal/cli/daemon.go` (factor `func (a *app) daemonDial() nodeconn.DaemonDial` out of `daemonDialer`, so both dialers share the version note and start logic)
- Modify: `internal/cli/root.go` (register `newProxyCmd(a)`)
- Modify: `README.md` (new `## Proxy (iOS app)` section after `## The daemon`; add the command to `## Commands`)
- Test: `internal/cli/proxy_test.go`

**Interfaces:**
- Consumes: `proxy.Server`, `proxy.Instance`, `proxy.TXT`, `proxy.Interfaces`, `proxy.Advertise` (Tasks 4–5), `DaemonDial.RawDialer` (Task 3).
- Produces: `func newProxyCmd(a *app) *cobra.Command`. Flags: `--listen` (string, default `":4403"`), `--backlog` (bool), `--no-mdns` (bool).

RunE order:
1. If `a.DaemonSocket == "" || a.noDaemon`, return the error `flokk proxy shares the daemon's node link and can't run with --no-daemon or FLOKK_NO_DAEMON`.
2. `resolveConn`, then `RawDialer` (errors wrapped with `r.Wrap`).
3. `net.Listen("tcp", listen)` (error: `listen on %s: %w`).
4. Unless `--no-mdns`, and when `Interfaces` says to advertise: `a.connect(cmd)` reads the state, then closes the client. `Advertise(Instance(st), port, TXT(st), ifaces)`, with `defer stop()`. Print `advertising "<instance>" over Bonjour` to stderr. Any mDNS failure prints `warning: not advertising over Bonjour: <err>` and the proxy keeps going.
5. Print `proxy listening on <ln.Addr()> for <r> — anyone who can reach it controls the node` to stderr.
6. `(&proxy.Server{Dial: dial, Logf: <stderr printf with newline>}).Serve(cmdContext(cmd), ln)`.

- [ ] **Step 1: Write the failing tests.**
  - `TestProxyRefusesWithoutDaemon`: `runCLI(t, fakedevice.New(), "", "proxy", "--no-mdns")` returns an error containing `"--no-daemon"`.
  - `TestProxyReportsListenError`: with `newTestDaemon(t, d)`, `td.run(t, ctx, "proxy", "--no-mdns", "--listen", "not-an-addr")` returns an error containing `"listen on not-an-addr"`.
- [ ] **Step 2: Run** `go test ./internal/cli/ -run Proxy`. Expected: FAIL (unknown command).
- [ ] **Step 3: Implement** `proxy.go`, the `daemonDial` refactor and the registration.
- [ ] **Step 4: Write the README section.** Cover: why (the node takes one client per link), `flokk proxy` with its flags, connecting the iOS app (pick "flokk proxy - …" in the app's TCP list, not the node itself; enter host:4403 by hand over Tailscale, where Bonjour doesn't reach), and the security warning (anyone who can reach the port controls the node, including admin; use `--listen` to bind one address and `--no-mdns` to stay off Bonjour).
- [ ] **Step 5: Run** `go vet ./... && go test -race ./...`. Expected: PASS.
- [ ] **Step 6: Manual check** (record the results in the PR). Run `go run ./cmd/flokk proxy` against a real node. `dns-sd -B _meshtastic._tcp` lists the proxy and `dns-sd -L "<instance>" _meshtastic._tcp` shows the TXT records. The iOS app connects alongside `flokk listen` and ircmesh. Note how the open questions from issue #1 turned out (split handshake, `fileInfo`, shared `queueStatus` broadcasts).
- [ ] **Step 7: Commit** `feat(cli): flokk proxy serves the node link to the iOS app (#1)`.
