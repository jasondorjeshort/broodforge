// SPDX-License-Identifier: GPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWriteDocRenames: WriteDoc writes beside the file and renames over it
// (decisions/0027-setup-guided.md), so the directory holds the file alone afterwards; a rename
// that cannot happen (the path is a directory) leaves what was there and no new file behind.
func TestWriteDocRenames(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config", "projects", "demo.json")
	for _, id := range []string{"demo", "demo2"} {
		if err := WriteDoc(path, SetupProject(SetupProjectOptions{ID: id, Name: id, Canonical: "/c", Handoff: HandoffPush})); err != nil {
			t.Fatalf("WriteDoc: %v", err)
		}
		d, _, err := ReadDoc(path)
		if err != nil || d == nil || d.String("id") != id {
			t.Fatalf("after writing %s: %v %v", id, d, err)
		}
		ents, err := os.ReadDir(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		if len(ents) != 1 || ents[0].Name() != "demo.json" {
			t.Errorf("the directory holds %v, want demo.json alone", names(ents))
		}
	}

	blocked := filepath.Join(dir, "blocked.json")
	if err := os.MkdirAll(filepath.Join(blocked, "inside"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := WriteDoc(blocked, SetupProject(SetupProjectOptions{ID: "x", Name: "x", Canonical: "/c"})); err == nil {
		t.Error("WriteDoc over a directory succeeded")
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(ents); len(got) != 2 || got[0] != "blocked.json" || got[1] != "config" {
		t.Errorf("the failed write left %v", got)
	}
	if _, err := os.Stat(filepath.Join(blocked, "inside")); err != nil {
		t.Errorf("the failed write changed what was there: %v", err)
	}
}

func names(ents []os.DirEntry) []string {
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}
