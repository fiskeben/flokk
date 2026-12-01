# Rename meshtastik to flokk Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Rename the project, binary, module, environment variables, paths, release tooling and docs from `meshtastik` to `flokk`, moving existing users' config folder silently.

**Architecture:** A mechanical rename across Go code and tooling, plus one small behaviour: `devices.Path()` renames `<UserConfigDir>/meshtastik` to `<UserConfigDir>/flokk` once. `ircmesh` keeps its name. The Homebrew tap gets a `cask_renames.json` only after the first flokk release has published `Casks/flokk.rb`.

**Tech Stack:** Go (module `flokk`), cobra, GoReleaser v2, Homebrew casks.

**Spec:** `docs/superpowers/specs/2026-12-01-rename-to-flokk-design.md`

## Global Constraints

- New name everywhere user-facing: `flokk` (lowercase); env prefix `FLOKK_`.
- Env vars: `FLOKK_DEVICE`, `FLOKK_PORT`, `FLOKK_HOST`, `FLOKK_BLE`, `FLOKK_DEVICES`, `FLOKK_SOCKET`, `FLOKK_NO_DAEMON`, `FLOKK_IRC_PASSWORD`. `MESHTASTIK_*` are not read at all, and nothing warns about them.
- Socket: `$FLOKK_SOCKET`, else `$XDG_RUNTIME_DIR/flokk.sock`, else `flokk-<uid>.sock` in the temp dir.
- Config folder migration is silent: no output, errors ignored.
- `ircmesh` keeps its name, and so does its state folder `<UserConfigDir>/ircmesh`.
- Do not edit the dated files already in `docs/superpowers/` (they are records), apart from this plan and its spec.
- The real protocol name `meshtastic` (with a c), e.g. protobuf import paths, must not change.
- Repo URL in config and docs: `https://github.com/fiskeben/flokk`.
- README trademark statement, verbatim: "Meshtastic® is a registered trademark of Meshtastic LLC. Meshtastic software components are released under various licenses, see GitHub for details. No warranty is provided - use at your own risk."

## Review Focus

1. Both `meshtastik` and `flokk` config folders exist: neither is touched, and `flokk` is used. (Test in Task 2.)
2. `FLOKK_DEVICES` set: no migration happens, even when `meshtastik` exists. (Test in Task 2.)
3. Old folder can't be moved (e.g. the parent isn't writable): `Path()` still returns the `flokk` path and prints nothing. (Test in Task 2.)
4. gofmt alignment shifts because names changed length (`MESHTASTIK_` → `FLOKK_` in aligned struct literals or comments). (`gofmt -l` check in Task 1.)
5. A stray `meshtastik` left in user-facing text, or `meshtastic` (with a c) changed by mistake. (Grep checks in Tasks 1, 3 and 4.)

---

### Task 1: Rename the Go module, binary, env vars and paths

**Files:**
- Modify: `go.mod` (module line)
- Move: `cmd/meshtastik/` → `cmd/flokk/` (`main.go`, `main_test.go`)
- Modify: every `*.go` file containing `meshtastik` or `MESHTASTIK` (about 85 files; includes `internal/cli/root.go`, `internal/cli/config.go`, `internal/cli/dest.go`, `internal/cli/use.go`, `internal/daemon/protocol.go`, `internal/daemon/client.go`, `internal/daemon/server.go`, `internal/devices/devices.go`, `internal/nodeconn/nodeconn.go`, `cmd/ircmesh/main.go`, and their tests)

**Interfaces:**
- Produces: module path `flokk`; `devices.Path()` returning `$FLOKK_DEVICES` or `<UserConfigDir>/flokk/devices.yaml`; `daemon.SocketPath()` per Global Constraints; `nodeconn.ConnEnv = []string{"FLOKK_DEVICE", "FLOKK_PORT", "FLOKK_HOST", "FLOKK_BLE"}`.

- [ ] **Step 1: Rename the module and the command directory**

```bash
go mod edit -module flokk
git mv cmd/meshtastik cmd/flokk
```

- [ ] **Step 2: Replace the name in all Go files, env prefix first**

```bash
git ls-files '*.go' | xargs sed -i '' -e 's/MESHTASTIK_/FLOKK_/g' -e 's/meshtastik/flokk/g'
```

This covers imports (`flokk/internal/...`), cobra `Use`, `version` output, the daemon log line, help and error text, `keySentinel` (`flokk:redacted-private-key`), the `flokk/dest` and `flokk/changes` annotations, socket names and the config folder name, consistently in code and tests.

- [ ] **Step 3: Check that nothing is left and `meshtastic` is intact**

Run: `git grep -n -i meshtastik -- '*.go'`
Expected: no output.

Run: `git diff -- '*.go' | grep '^[-+]' | grep -v '^[-+][-+]' | grep -ci 'meshtastic[^k]'` and compare with the same count on `^-` lines only.
Expected: the same number of `meshtastic` (with a c) mentions on removed and added lines, so none was altered. The sed pattern only matches the `k` spelling, so this is a sanity check.

- [ ] **Step 4: Fix formatting**

Run: `gofmt -l .`
If it lists files, run `gofmt -w` on them. Expected: `gofmt -l .` prints nothing.

- [ ] **Step 5: Build and test**

Run: `go build ./... && make check`
Expected: build succeeds; vet clean; all tests PASS.

- [ ] **Step 6: Commit**

```bash
git add -A go.mod cmd internal
git commit -m "refactor: rename module, binary, env vars and paths to flokk (#17)"
```

---

### Task 2: Silently move the old config folder

**Files:**
- Modify: `internal/devices/devices.go` (`Path`, new `migrateLegacyDir`)
- Test: `internal/devices/devices_test.go`

**Interfaces:**
- Consumes: `devices.Path()` from Task 1.
- Produces: `func migrateLegacyDir(configDir string)`: if `configDir/meshtastik` exists and `configDir/flokk` does not, `os.Rename` the first to the second; otherwise, or on any error, do nothing. `Path()` calls it with `os.UserConfigDir()` just before returning the default path, and never when `FLOKK_DEVICES` is set.

- [ ] **Step 1: Write the failing tests**

```go
func TestMigrateLegacyDirMovesOldFolder(t *testing.T) {
	cfg := t.TempDir()
	old := filepath.Join(cfg, "meshtastik")
	os.MkdirAll(old, 0o700)
	os.WriteFile(filepath.Join(old, "devices.yaml"), []byte("current: home\n"), 0o600)

	migrateLegacyDir(cfg)

	got, err := os.ReadFile(filepath.Join(cfg, "flokk", "devices.yaml"))
	// err == nil, string(got) == "current: home\n"
	// os.Stat(old) reports os.IsNotExist
}

func TestMigrateLegacyDirKeepsBothWhenNewExists(t *testing.T) {
	// create cfg/meshtastik/devices.yaml ("old") and cfg/flokk/devices.yaml ("new")
	migrateLegacyDir(cfg)
	// both files still exist with their original contents
}

func TestMigrateLegacyDirNoOldFolder(t *testing.T) {
	cfg := t.TempDir()
	migrateLegacyDir(cfg)
	// os.Stat(filepath.Join(cfg, "flokk")) reports os.IsNotExist (nothing created)
}

func TestMigrateLegacyDirIgnoresRenameError(t *testing.T) {
	// skip on windows and when os.Getuid() == 0
	// create cfg/meshtastik/devices.yaml, then os.Chmod(cfg, 0o500); t.Cleanup restores 0o700
	migrateLegacyDir(cfg) // must not panic
	// cfg/meshtastik/devices.yaml still exists; cfg/flokk does not
}

func TestPathSkipsMigrationWhenFlokkDevicesSet(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	cfg, _ := os.UserConfigDir()
	// create cfg/meshtastik/devices.yaml
	t.Setenv("FLOKK_DEVICES", filepath.Join(home, "elsewhere.yaml"))

	// Path() == filepath.Join(home, "elsewhere.yaml")
	// cfg/meshtastik still exists; cfg/flokk does not
}

func TestPathMigratesAndReturnsFlokkPath(t *testing.T) {
	// same HOME/XDG_CONFIG_HOME setup, FLOKK_DEVICES set to ""
	// create cfg/meshtastik/devices.yaml
	// Path() == filepath.Join(cfg, "flokk", "devices.yaml") and that file exists
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/devices/ -run 'MigrateLegacy|PathSkips|PathMigrates' -v`
Expected: FAIL to compile with `undefined: migrateLegacyDir`.

- [ ] **Step 3: Implement `migrateLegacyDir(configDir string)` and call it from `Path()`**

Use `os.Stat` on both folders (old must be a directory, new must not exist), then `os.Rename`; ignore every error. Update `Path`'s doc comment to mention the one-time move from `meshtastik`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/devices/ -v && make check`
Expected: all PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/devices
git commit -m "feat(devices): move the meshtastik config folder to flokk (#17)"
```

---

### Task 3: Build and release tooling

**Files:**
- Modify: `Makefile` (lines 1, 2, 5, 57)
- Modify: `.gitignore` (`/meshtastik` → `/flokk`)
- Modify: `.goreleaser.yaml` (`project_name`, both builds' `main`/`binary`/`ldflags`, cask `name`, `binaries: [flokk, ircmesh]`, `homepage: https://github.com/fiskeben/flokk`, `commit_msg_template: "flokk {{ .Tag }}"`, quarantine path `{{ .StagedPath }}/flokk`)
- Check: `.github/workflows/*.yml` (no name today; change only if the grep finds one)

**Interfaces:**
- Consumes: `cmd/flokk` and module `flokk` from Task 1 (ldflags `-X flokk/internal/cli.version=...`).

- [ ] **Step 1: Replace the name in the tooling files**

```bash
sed -i '' -e 's#github.com/fiskeben/meshtastik#github.com/fiskeben/flokk#g' -e 's/meshtastik/flokk/g' Makefile .gitignore .goreleaser.yaml
```

- [ ] **Step 2: Check that nothing is left**

Run: `git grep -n -i meshtastik -- Makefile .gitignore .goreleaser.yaml .github`
Expected: no output.

- [ ] **Step 3: Build and validate the release config**

Run: `make build && ./flokk version && make release-check && make snapshot`
Expected: `flokk <version>` printed; the GoReleaser check passes; `dist/homebrew/Casks/flokk.rb` exists and lists `flokk` and `ircmesh` as binaries.

- [ ] **Step 4: Commit**

```bash
git add Makefile .gitignore .goreleaser.yaml
git commit -m "build: release as flokk (#17)"
```

---

### Task 4: Docs, README trademark statement, release notes

**Files:**
- Modify: `README.md`
- Modify: `docs/releasing.md`
- Modify: `docs/smoke-test.md`
- Create: `docs/release-notes-flokk.md` (text for the first flokk GitHub release; the user pastes it in)

**Interfaces:**
- Consumes: names from Tasks 1 to 3.

- [ ] **Step 1: Replace the name and URLs in the three existing docs**

```bash
sed -i '' -e 's#github.com/fiskeben/meshtastik#github.com/fiskeben/flokk#g' -e 's/MESHTASTIK_/FLOKK_/g' -e 's/meshtastik/flokk/g' README.md docs/releasing.md docs/smoke-test.md
```

Then reread `README.md`'s devices bullet: it must still say saved devices live in `~/Library/Application Support/flokk` (macOS) / `~/.config/flokk` (Linux), and add "(moved there from `meshtastik` automatically)".

- [ ] **Step 2: Add the README's name line, compatibility line and trademark section**

- Right under `# flokk`: one line explaining the name (Norwegian for "flock": many radios acting as one, each talking to its neighbours).
- The first paragraph keeps saying it administers a local Meshtastic radio node, phrased as working *with* Meshtastic, with no hint of endorsement.
- A `## Trademark` section at the end with the verbatim statement from Global Constraints, plus: "flokk is not affiliated with or endorsed by the Meshtastic project."

- [ ] **Step 3: Add the one-time tap migration to `docs/releasing.md`**

A short section "Renamed from meshtastik (one-time)" saying: after the first flokk release has pushed `Casks/flokk.rb` to `fiskeben/homebrew-tap`, add `cask_renames.json` containing `{"meshtastik": "flokk"}` to the tap root and delete `Casks/meshtastik.rb` in the same commit. Never add the rename file before `flokk.rb` exists, or `brew update` would move users to a cask that isn't there.

- [ ] **Step 4: Write `docs/release-notes-flokk.md`**

Four bullets, from the spec's "Release notes" section: the tool is now `flokk` (Homebrew: `brew update && brew upgrade`); rename `MESHTASTIK_*` variables to `FLOKK_*`; run `meshtastik daemon stop` before upgrading; saved devices move automatically.

- [ ] **Step 5: Check that only the intended mentions are left**

Run: `git grep -n -i meshtastik -- ':!docs/superpowers'`
Expected: only the migration mentions: `internal/devices/devices.go` (legacy folder name and its comment), its tests, the README devices bullet, the `docs/releasing.md` one-time section, and `docs/release-notes-flokk.md`.

- [ ] **Step 6: Commit**

```bash
git add README.md docs/releasing.md docs/smoke-test.md docs/release-notes-flokk.md
git commit -m "docs: rename to flokk and add Meshtastic trademark statement (#17)"
```

---

### After the branch is merged (done by or with the user, not by the implementer)

These change things outside this repo, so each needs the user's go-ahead:

1. Rename the GitHub repo `fiskeben/meshtastik` → `fiskeben/flokk` (Settings → General). Check that the `HOMEBREW_TAP_GITHUB_TOKEN` secret is still there.
   Then point the local checkout at it: `git remote set-url origin https://github.com/fiskeben/flokk.git` (otherwise local `make snapshot` output keeps the old download URLs).
2. Tag the next release (`v0.9.0`) and paste `docs/release-notes-flokk.md` into the release.
3. Once `Casks/flokk.rb` is in the tap: add `cask_renames.json` and delete `Casks/meshtastik.rb` (see `docs/releasing.md`).
4. Reply on issue #17 and close it.
