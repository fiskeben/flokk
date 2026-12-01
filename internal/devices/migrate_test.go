package devices

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// writeFile creates path, and its parent folders, holding body.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// isolateConfig points os.UserConfigDir at a fresh folder and returns it.
func isolateConfig(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("AppData", filepath.Join(home, "AppData")) // Windows
	t.Setenv("FLOKK_DEVICES", "")
	cfg, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestMigrateLegacyDirMovesOldFolder(t *testing.T) {
	cfg := t.TempDir()
	old := filepath.Join(cfg, "meshtastik")
	writeFile(t, filepath.Join(old, "devices.yaml"), "current: home\n")

	migrateLegacyDir(cfg)

	if got := readFile(t, filepath.Join(cfg, "flokk", "devices.yaml")); got != "current: home\n" {
		t.Errorf("moved file holds %q", got)
	}
	if exists(old) {
		t.Error("old folder still there")
	}
}

func TestMigrateLegacyDirKeepsBothWhenNewExists(t *testing.T) {
	cfg := t.TempDir()
	oldFile := filepath.Join(cfg, "meshtastik", "devices.yaml")
	newFile := filepath.Join(cfg, "flokk", "devices.yaml")
	writeFile(t, oldFile, "old")
	writeFile(t, newFile, "new")

	migrateLegacyDir(cfg)

	if got := readFile(t, oldFile); got != "old" {
		t.Errorf("old file holds %q", got)
	}
	if got := readFile(t, newFile); got != "new" {
		t.Errorf("new file holds %q", got)
	}
}

func TestMigrateLegacyDirNoOldFolder(t *testing.T) {
	cfg := t.TempDir()

	migrateLegacyDir(cfg)

	if exists(filepath.Join(cfg, "flokk")) {
		t.Error("created a flokk folder from nothing")
	}
}

func TestMigrateLegacyDirIgnoresRenameError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder the user can't write to")
	}
	cfg := t.TempDir()
	oldFile := filepath.Join(cfg, "meshtastik", "devices.yaml")
	writeFile(t, oldFile, "old")
	if err := os.Chmod(cfg, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(cfg, 0o700) })

	migrateLegacyDir(cfg)

	if !exists(oldFile) {
		t.Error("old file gone")
	}
	if exists(filepath.Join(cfg, "flokk")) {
		t.Error("flokk folder appeared")
	}
}

func TestPathSkipsMigrationWhenFlokkDevicesSet(t *testing.T) {
	cfg := isolateConfig(t)
	writeFile(t, filepath.Join(cfg, "meshtastik", "devices.yaml"), "old")
	elsewhere := filepath.Join(t.TempDir(), "elsewhere.yaml")
	t.Setenv("FLOKK_DEVICES", elsewhere)

	if got := Path(); got != elsewhere {
		t.Errorf("Path() = %q, want %q", got, elsewhere)
	}
	if !exists(filepath.Join(cfg, "meshtastik")) || exists(filepath.Join(cfg, "flokk")) {
		t.Error("migrated although FLOKK_DEVICES is set")
	}
}

func TestPathMigratesAndReturnsFlokkPath(t *testing.T) {
	cfg := isolateConfig(t)
	writeFile(t, filepath.Join(cfg, "meshtastik", "devices.yaml"), "old")

	want := filepath.Join(cfg, "flokk", "devices.yaml")
	if got := Path(); got != want {
		t.Errorf("Path() = %q, want %q", got, want)
	}
	if got := readFile(t, want); got != "old" {
		t.Errorf("devices file holds %q", got)
	}
}
