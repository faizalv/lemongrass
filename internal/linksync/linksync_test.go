// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksync

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/link"
)

func TestNormalizeOrigin(t *testing.T) {
	cases := []struct {
		raw, want string
	}{
		{"https://GitHub.com/Acme/Demo.git", "github.com/Acme/Demo"},
		{"git@github.com:Acme/Demo.git", "github.com/Acme/Demo"},
		{"ssh://git@GitHub.COM/Acme/Demo.git/", "github.com/Acme/Demo"},
		{"http://user:pass@Example.ORG:8080/team/app.git", "example.org:8080/team/app"},
		{"git://gitlab.example.com/group/sub/repo", "gitlab.example.com/group/sub/repo"},
		{"   ", ""},
	}
	for _, tc := range cases {
		if got := NormalizeOrigin(tc.raw); got != tc.want {
			t.Errorf("NormalizeOrigin(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestScanBiblioIncludesMailboxExcludesNestedGitSymlinksAndOversize(t *testing.T) {
	projDir := t.TempDir()
	bib := filepath.Join(projDir, "biblio")
	mustWrite := func(rel string, data []byte) {
		p := filepath.Join(bib, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	mustWrite("books/guide/intro.md", []byte("# Intro\n"))
	mustWrite("mailbox/in/abc/manifest.json", []byte(`{"v":1}`))
	// Nested git repo must be skipped completely.
	mustWrite("scratchpad/nested/.git/HEAD", []byte("ref: refs/heads/main\n"))
	mustWrite("scratchpad/nested/file.md", []byte("ignored"))

	// Symlink must be skipped.
	if runtime.GOOS != "windows" {
		target := filepath.Join(t.TempDir(), "ext.md")
		os.WriteFile(target, []byte("outside"), 0o644)
		if err := os.Symlink(target, filepath.Join(bib, "link.md")); err != nil {
			t.Fatal(err)
		}
	}

	// Oversize (>50 MiB) sparse file: must be skipped and preserve lastSynced entry if synced before.
	bigRel := "scratchpad/task1/huge.bin"
	bigPath := filepath.Join(bib, filepath.FromSlash(bigRel))
	os.MkdirAll(filepath.Dir(bigPath), 0o755)
	f, err := os.Create(bigPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(link.MaxObjectFileSize + 1024); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	prevEntry := link.FileEntry{Path: bigRel, Hash: link.HashContent([]byte("old small")), Size: 9}
	res, err := ScanBiblio(projDir, nil, []link.FileEntry{prevEntry})
	if err != nil {
		t.Fatalf("ScanBiblio: %v", err)
	}
	if len(res.Skipped) != 1 || res.Skipped[0].Path != bigRel {
		t.Fatalf("expected skipped oversize file, got %+v", res.Skipped)
	}

	paths := map[string]link.FileEntry{}
	for _, fe := range res.Files {
		paths[fe.Path] = fe
	}
	if _, ok := paths["books/guide/intro.md"]; !ok {
		t.Error("missing books/guide/intro.md")
	}
	if _, ok := paths["mailbox/in/abc/manifest.json"]; !ok {
		t.Error("missing mailbox/in/abc/manifest.json")
	}
	if _, ok := paths["scratchpad/nested/file.md"]; ok {
		t.Error("nested git repo was not excluded")
	}
	if _, ok := paths["link.md"]; ok {
		t.Error("symlink was not excluded")
	}
	if got, ok := paths[bigRel]; !ok || got.Hash != prevEntry.Hash {
		t.Fatalf("oversize file did not preserve lastSynced entry: got=%+v want=%+v", got, prevEntry)
	}

	// Verify size+mtime hash cache returns cached hash without re-reading for settled files.
	introPath := filepath.Join(bib, "books/guide/intro.md")
	oldTime := time.Now().Add(-10 * time.Second)
	if err := os.Chtimes(introPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	resSettled, err := ScanBiblio(projDir, nil, []link.FileEntry{prevEntry})
	if err != nil {
		t.Fatal(err)
	}
	cache := resSettled.Cache
	cachedIntro := cache["books/guide/intro.md"]
	cachedIntro.Hash = link.HashContent([]byte("sentinel-cached-hash"))
	cache["books/guide/intro.md"] = cachedIntro
	res2, err := ScanBiblio(projDir, cache, []link.FileEntry{prevEntry})
	if err != nil {
		t.Fatal(err)
	}
	foundCached := false
	for _, fe := range res2.Files {
		if fe.Path == "books/guide/intro.md" && fe.Hash == cachedIntro.Hash {
			foundCached = true
		}
	}
	if !foundCached {
		t.Fatal("ScanBiblio did not reuse size+mtime hash cache")
	}
}

func TestMergeTextCases(t *testing.T) {
	t.Run("non-overlapping merges cleanly", func(t *testing.T) {
		base := []byte("a\nb\nc\nd\ne\n")
		ours := []byte("A\nb\nc\nd\ne\n")
		theirs := []byte("a\nb\nc\nd\nE\n")
		merged, conf := MergeText(base, ours, theirs, "desk", "v2")
		if conf {
			t.Fatalf("unexpected conflict:\n%s", merged)
		}
		if string(merged) != "A\nb\nc\nd\nE\n" {
			t.Fatalf("got %q", string(merged))
		}
	})

	t.Run("identical edits merge to one", func(t *testing.T) {
		base := []byte("a\nb\nc\n")
		ours := []byte("a\nB\nc\n")
		theirs := []byte("a\nB\nc\n")
		merged, conf := MergeText(base, ours, theirs, "desk", "v2")
		if conf || string(merged) != "a\nB\nc\n" {
			t.Fatalf("conf=%v got=%q", conf, string(merged))
		}
	})

	t.Run("adjacent edits conflict", func(t *testing.T) {
		base := []byte("line1\nline2\nline3\n")
		ours := []byte("LINE1\nline2\nline3\n")
		theirs := []byte("line1\nLINE2\nline3\n")
		merged, conf := MergeText(base, ours, theirs, "desk", "v2")
		if !conf || !HasConflictMarkers(merged) {
			t.Fatalf("expected adjacent edit conflict, conf=%v merged=%q", conf, string(merged))
		}
	})

	t.Run("CRLF line endings preserved", func(t *testing.T) {
		base := []byte("a\r\nb\r\nc\r\nd\r\n")
		ours := []byte("A\r\nb\r\nc\r\nd\r\n")
		theirs := []byte("a\r\nb\r\nc\r\nD\r\n")
		merged, conf := MergeText(base, ours, theirs, "desk", "v2")
		if conf || string(merged) != "A\r\nb\r\nc\r\nD\r\n" {
			t.Fatalf("CRLF not preserved: conf=%v got=%q", conf, string(merged))
		}
	})
}

func TestMergeTreesBinaryDeleteModifyAndBlockingCheck(t *testing.T) {
	base := map[string][]byte{
		"keep.txt":   []byte("same\n"),
		"delmod.txt": []byte("orig\n"),
		"delone.txt": []byte("gone\n"),
		"pic.bin":    {0x00, 0x01, 0x02},
		"note.md":    []byte("one\ntwo\n"),
	}
	ours := map[string][]byte{
		"keep.txt": []byte("same\n"),
		// delmod.txt deleted on ours, modified on theirs -> delete-modify keeping theirs
		// delone.txt deleted on ours, unchanged on theirs -> cleanly deleted
		"pic.bin": {0x00, 0x0A, 0x0B},
		"note.md": []byte("ONE\ntwo\n"),
	}
	theirs := map[string][]byte{
		"keep.txt":   []byte("same\n"),
		"delmod.txt": []byte("updated by theirs\n"),
		"delone.txt": []byte("gone\n"),
		"pic.bin":    {0x00, 0x0C, 0x0D},
		"note.md":    []byte("ONE-THEIRS\ntwo\n"),
	}

	written, deleted, conflicts := MergeTrees(base, ours, theirs, "desk", "v2")
	if len(deleted) != 1 || deleted[0] != "delone.txt" {
		t.Fatalf("unexpected deleted: %v", deleted)
	}
	if string(written["delmod.txt"]) != "updated by theirs\n" {
		t.Fatalf("delete-modify did not keep changed file: %q", written["delmod.txt"])
	}
	if !bytes.Equal(written["pic.bin"], ours["pic.bin"]) {
		t.Fatal("binary conflict did not keep ours")
	}
	if !bytes.Equal(written["pic.theirs.bin"], theirs["pic.bin"]) {
		t.Fatal("binary conflict did not write pic.theirs.bin")
	}
	if !HasConflictMarkers(written["note.md"]) {
		t.Fatalf("expected conflict markers in note.md: %q", written["note.md"])
	}

	kinds := map[string]ConflictKind{}
	for _, c := range conflicts {
		kinds[c.Path] = c.Kind
	}
	if kinds["delmod.txt"] != ConflictDeleteModify || kinds["pic.bin"] != ConflictBinary || kinds["note.md"] != ConflictContent {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}

	// Verify UnresolvedBlockingConflicts blocks on markers and .theirs, ignores delete-modify.
	projDir := t.TempDir()
	bib := filepath.Join(projDir, "biblio")
	os.MkdirAll(bib, 0o755)
	for rel, data := range written {
		os.WriteFile(filepath.Join(bib, filepath.FromSlash(rel)), data, 0o644)
	}
	blocking := UnresolvedBlockingConflicts(projDir, conflicts)
	if len(blocking) != 2 {
		t.Fatalf("expected 2 blocking conflicts (content + binary), got %+v", blocking)
	}

	// Resolve both conflicts and confirm blocking clears.
	os.WriteFile(filepath.Join(bib, "note.md"), []byte("resolved\n"), 0o644)
	os.Remove(filepath.Join(bib, "pic.theirs.bin"))
	if left := UnresolvedBlockingConflicts(projDir, conflicts); len(left) != 0 {
		t.Fatalf("expected 0 blocking conflicts after resolution, got %+v", left)
	}

	// Verify TheirsPath numbering when already taken.
	taken := map[string]bool{"dir/a.theirs.png": true, "dir/a.theirs-2.png": true}
	if got := TheirsPath("dir/a.png", func(p string) bool { return taken[p] }); got != "dir/a.theirs-3.png" {
		t.Fatalf("TheirsPath = %q, want dir/a.theirs-3.png", got)
	}
	_ = strings.TrimSpace
}
