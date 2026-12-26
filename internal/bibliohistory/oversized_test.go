// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package bibliohistory

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func resize(t *testing.T, root, rel string, size int64) {
	t.Helper()
	if err := os.Truncate(filepath.Join(root, filepath.FromSlash(rel)), size); err != nil {
		t.Fatal(err)
	}
}

func wantTracked(t *testing.T, r *Repo, want ...string) {
	t.Helper()
	if got := trackedPaths(t, r); !slices.Equal(got, want) {
		t.Fatalf("tracked %q, want %q", got, want)
	}
}

func TestSnapshotSkipsOversizedFile(t *testing.T) {
	r, work := newTestRepo(t)
	writeFile(t, work, "a.md", "a")
	writeFile(t, work, "scratchpad/task/at-limit.log", "")
	resize(t, work, "scratchpad/task/at-limit.log", maxFileBytes)
	writeFile(t, work, "scratchpad/task/over.log", "")
	resize(t, work, "scratchpad/task/over.log", maxFileBytes+1)

	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md", "scratchpad/task/at-limit.log")
}

func TestSnapshotFollowsFileAcrossTheLimit(t *testing.T) {
	r, work := newTestRepo(t)
	writeFile(t, work, "a.md", "a")
	writeFile(t, work, "run.log", "small")
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md", "run.log")

	resize(t, work, "run.log", maxFileBytes+1)
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md")
	if info, err := os.Stat(filepath.Join(work, "run.log")); err != nil || info.Size() != maxFileBytes+1 {
		t.Fatalf("the file on disk was touched: %v %v", info, err)
	}

	resize(t, work, "run.log", 3)
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md", "run.log")
}

// A snapshot that stops between staging and committing leaves content in the index that matches neither the last
// commit nor the file once it grows. Git refuses to drop such a path unless forced, but only sees the file when it
// runs inside the work tree.
func TestSnapshotDropsFileThatGrewAfterStaging(t *testing.T) {
	r, work := newTestRepo(t)
	writeFile(t, work, "a.md", "a")
	writeFile(t, work, "run.log", "one")
	mustSnapshot(t, r, nil)
	writeFile(t, work, "run.log", "two")
	if _, err := r.run(nil, nil, "add", "--all"); err != nil {
		t.Fatal(err)
	}

	resize(t, work, "run.log", maxFileBytes+1)
	t.Chdir(work)
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md")
}

func TestSnapshotExcludesOversizedFileLiterally(t *testing.T) {
	names := []string{"#x [1].log", "!y.log", " z\u00e9 .log"}
	if runtime.GOOS != "windows" {
		names = append(names, "w*?.log", "back\\slash.log", "line\nbreak.log", "trailing ")
	}
	r, work := newTestRepo(t)
	writeFile(t, work, "#x 1.log", "kept")
	writeFile(t, work, "wab.log", "kept")
	for _, name := range names {
		writeFile(t, work, name, "small")
	}
	mustSnapshot(t, r, nil)
	if got := trackedPaths(t, r); len(got) != len(names)+2 {
		t.Fatalf("tracked %q before growing", got)
	}

	for _, name := range names {
		resize(t, work, name, maxFileBytes+1)
	}
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "#x 1.log", "wab.log")
}

// git rewrites its index twice per commit. Whole, that is over 100 bytes per file, so a one-line edit would cost the
// drive in proportion to the size of the biblio.
func TestSnapshotDoesNotRewriteWholeIndex(t *testing.T) {
	r, work := newTestRepo(t)
	// Dated back, since git records again every file as new as its index.
	old := time.Now().Add(-time.Hour)
	for i := range 3000 {
		rel := fmt.Sprintf("scratchpad/task-%d/note-%d.md", i%30, i)
		writeFile(t, work, rel, "note")
		if err := os.Chtimes(filepath.Join(work, filepath.FromSlash(rel)), old, old); err != nil {
			t.Fatal(err)
		}
	}
	mustSnapshot(t, r, nil)
	writeFile(t, work, "scratchpad/task-7/note-7.md", "a longer note")
	mustSnapshot(t, r, nil)

	info, err := os.Stat(filepath.Join(r.gitDir, "index"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() > 50_000 {
		t.Fatalf("index is %d bytes after a one-file edit, so it is written whole", info.Size())
	}
}

func TestExcludeFileIsWrittenOnlyOnChange(t *testing.T) {
	r, work := newTestRepo(t)
	writeFile(t, work, "a.md", "a")
	mustSnapshot(t, r, nil)
	exclude := filepath.Join(r.gitDir, "info", "exclude")
	if err := os.Chmod(exclude, 0o400); err != nil {
		t.Fatal(err)
	}
	writeFile(t, work, "a.md", "b")
	mustSnapshot(t, r, nil)
}

func TestSnapshotSkipsLargeImages(t *testing.T) {
	r, work := newTestRepo(t)
	for _, name := range []string{"at-limit.png", "over.PNG", "over.jpg", "over.svg", "over.md"} {
		writeFile(t, work, name, "")
		resize(t, work, name, maxImageBytes+1)
	}
	resize(t, work, "at-limit.png", maxImageBytes)

	mustSnapshot(t, r, nil)
	wantTracked(t, r, "at-limit.png", "over.md", "over.svg")
}

func TestSnapshotSkipsCacheFolders(t *testing.T) {
	const tag = "Signature: 8a477f597d28d172789f06886806bc55\n# made by cargo\n"
	r, work := newTestRepo(t)
	writeFile(t, work, "a.md", "a")
	writeFile(t, work, "scratchpad/task/target/debug/out.d", "small")
	writeFile(t, work, "scratchpad/task/notes/CACHEDIR.TAG", "only the name")
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md", "scratchpad/task/notes/CACHEDIR.TAG", "scratchpad/task/target/debug/out.d")

	writeFile(t, work, "scratchpad/task/target/CACHEDIR.TAG", tag)
	mustSnapshot(t, r, nil)
	wantTracked(t, r, "a.md", "scratchpad/task/notes/CACHEDIR.TAG")
}
