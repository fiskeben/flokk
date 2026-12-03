package ircmesh

import (
	"go/build"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestBoundary keeps ircmesh's code off flokk's internals: it reaches the
// node only through the mesh package, and neither mesh nor irc depends on
// anything of flokk's. Tests may use flokk's fakes, through flokkmesh.
func TestBoundary(t *testing.T) {
	allowed := map[string][]string{
		".":    {"flokk/internal/ircmesh/irc", "flokk/internal/ircmesh/mesh"},
		"irc":  nil,
		"mesh": nil,
	}
	for dir, ok := range allowed {
		pkg, err := build.ImportDir(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range pkg.Imports {
			if strings.HasPrefix(imp, "flokk/") && !slices.Contains(ok, imp) {
				t.Errorf("%s imports %s; reach flokk through the mesh package instead", filepath.Join("internal/ircmesh", dir), imp)
			}
		}
	}
}
