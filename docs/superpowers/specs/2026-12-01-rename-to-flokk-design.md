# Rename meshtastik to flokk — design

Date: 2026-12-01
Status: agreed; ready to plan
Issue: #17

## Intent

A Meshtastic lead asked us to rename the project: "meshtastik" is too close
to the registered trademark Meshtastic, and the trademark guidelines forbid
names that are "confusingly similar to, or a play on" it. The new name is
**flokk** (Norwegian for "flock": many nodes acting as one, each talking to
its neighbours).

## Goals

- Nothing user-facing says "meshtastik" any more: binary, Go module, help
  text, environment variables, paths, Homebrew cask, docs, repo URL.
- Existing users keep their saved devices without doing anything.
- Homebrew users are moved from the `meshtastik` cask to `flokk` by
  `brew update`.
- The README describes compatibility with Meshtastic within the trademark
  guidelines, including their required statement.

## Non-goals

- Renaming `ircmesh`. "mesh" is a generic word; it keeps its name. Folding it
  into `flokk irc` may be a later, separate change.
- Rewriting history: the dated plans and specs in `docs/superpowers/` stay as
  they are, as records.
- Backwards compatibility for environment variables or the daemon socket
  (see below). There are very few users.

## Approaches considered

- **A. Clean break.** Rename everything; users move their config folder and
  rename variables by hand.
- **B. Keep old names working with a warning.** Read `MESHTASTIK_*` as a
  fallback with a deprecation warning, move the config folder with a notice,
  stop a leftover old daemon automatically.
- **C. Halfway.** Move the config folder, warn about (but ignore) old
  variables.

**Chosen:** A clean break, except the config folder, which is moved as in B
but silently. Few users makes a clean break manageable; the config folder is
the one thing users can't easily see or fix themselves.

## Design

### Renamed

| Before | After |
|---|---|
| Go module `meshtastik` | `flokk` (all `meshtastik/internal/...` imports) |
| `cmd/meshtastik`, binary `meshtastik` | `cmd/flokk`, binary `flokk` |
| `MESHTASTIK_DEVICE`, `_PORT`, `_HOST`, `_BLE`, `_DEVICES`, `_SOCKET`, `_NO_DAEMON`, `_IRC_PASSWORD` | `FLOKK_*`, same suffixes. Old names are ignored, with no warning. |
| Socket `$XDG_RUNTIME_DIR/meshtastik.sock`, `meshtastik-<uid>.sock` | `flokk.sock`, `flokk-<uid>.sock` |
| Config folder `<UserConfigDir>/meshtastik` | `<UserConfigDir>/flokk` (migrated, below) |
| Cobra `Use`, `version` output, daemon log line, help/examples/error text | `flokk` |
| Internal strings (`keySentinel`, `meshtastik/dest`, `meshtastik/changes` annotations) | `flokk:...`, `flokk/...` (never written to disk, so safe to rename) |
| `.goreleaser.yaml` project name, builds, ldflags, cask name/homepage/commit message/quarantine step | `flokk` |
| `Makefile`, `.gitignore`, CI workflows | `flokk` |
| `README.md`, `docs/releasing.md`, `docs/smoke-test.md` | `flokk`, new repo URL |
| `ircmesh` references to "the meshtastik daemon", `meshtastik device list`, version note | `flokk` |

### Config folder migration

In `devices.Path()`, when `FLOKK_DEVICES` is unset: if
`<UserConfigDir>/meshtastik` exists and `<UserConfigDir>/flokk` does not,
rename the former to the latter. Silent: no output, errors ignored (a failed
move leaves the user with an empty device list, which they can fix by hand).
`flokk` and `ircmesh` both get it, since both call `devices.Path()`.
`ircmesh`'s own state folder (`<UserConfigDir>/ircmesh`) is untouched.

### Homebrew

- The cask is published as `flokk` (GoReleaser config).
- A `cask_renames.json` with `{"meshtastik": "flokk"}` is added to
  `fiskeben/homebrew-tap`, so `brew update` migrates installed casks
  (supported in third-party taps: `Tap#cask_renames`, applied by
  `brew update-report`). The old `Casks/meshtastik.rb` is removed from the tap
  when `flokk.rb` lands.
- `docs/releasing.md` is updated with the new names.

### README

- Title and text say flokk; one line on the name.
- States that flokk works with Meshtastic nodes, without implying
  endorsement, and includes the statement the guidelines require:
  "Meshtastic® is a registered trademark of Meshtastic LLC. Meshtastic
  software components are released under various licenses, see GitHub for
  details. No warranty is provided - use at your own risk."
- Install instructions: `brew install --cask fiskeben/tap/flokk`.

### Release notes for the first flokk release

- The tool is now `flokk`; Homebrew users get it with `brew update && brew
  upgrade`.
- Rename `MESHTASTIK_*` variables to `FLOKK_*`.
- Run `meshtastik daemon stop` before upgrading; otherwise the old daemon
  holds the node until its idle timeout.
- Saved devices move automatically.

### Done by the user (outside the code)

- Rename the GitHub repo `fiskeben/meshtastik` → `fiskeben/flokk` (GitHub
  redirects old URLs). The `HOMEBREW_TAP_GITHUB_TOKEN` secret moves with
  the repo.
- Optionally rename the local checkout folder.
- Reply on issue #17.

## Left to the builder

- Exact shape of the migration helper and its test (temporary
  `UserConfigDir` via `HOME`/`XDG_CONFIG_HOME`).
- Order of steps, as long as each commit builds and tests pass.
- Wording of the README's name line.
