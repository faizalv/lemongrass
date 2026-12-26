// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package bibliohistory

import (
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func snapshotAt(t *testing.T, r *Repo, at time.Time) {
	t.Helper()
	old := clock
	clock = func() time.Time { return at }
	defer func() { clock = old }()
	if !mustSnapshot(t, r, nil) {
		t.Fatalf("no commit at %v", at)
	}
}

func fileAt(t *testing.T, r *Repo, rev, path string) string {
	t.Helper()
	out, err := r.run(nil, nil, "cat-file", "blob", rev+":"+path)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestPruneKeepsWindowAndStateAtCutoff(t *testing.T) {
	r, work := newTestRepo(t)
	now := time.Now()
	day := 24 * time.Hour

	writeFile(t, work, "books/a.md", "100 days\n")
	writeFile(t, work, "books/gone.md", "deleted later\n")
	snapshotAt(t, r, now.Add(-100*day))
	writeFile(t, work, "books/a.md", "95 days\n")
	snapshotAt(t, r, now.Add(-95*day))
	if err := os.Remove(filepath.Join(work, "books", "gone.md")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, work, "books/a.md", "80 days\n")
	snapshotAt(t, r, now.Add(-80*day))
	writeFile(t, work, "books/a.md", "today\n")
	snapshotAt(t, r, now)
	writeFile(t, work, "books/a.md", "not committed yet\n")

	dropped, err := r.Prune(now.Add(-90*day), 7*day)
	if err != nil {
		t.Fatal(err)
	}
	if dropped != 1 {
		t.Fatalf("dropped = %d, want 1", dropped)
	}
	if got := commitCount(t, r); got != 3 {
		t.Fatalf("commits = %d, want 3", got)
	}

	out, err := r.run(nil, nil, "rev-list", "--max-parents=0", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSpace(string(out))
	if got := fileAt(t, r, root, "books/a.md"); got != "95 days\n" {
		t.Fatalf("root a.md = %q", got)
	}
	if got := fileAt(t, r, root, "books/gone.md"); got != "deleted later\n" {
		t.Fatalf("root gone.md = %q", got)
	}
	if got := fileAt(t, r, "HEAD", "books/a.md"); got != "today\n" {
		t.Fatalf("head a.md = %q", got)
	}
	when, err := r.commitTime(root)
	if err != nil {
		t.Fatal(err)
	}
	if d := when.Sub(now.Add(-95 * day)); d < -time.Second || d > time.Second {
		t.Fatalf("root date moved by %v", d)
	}

	data, err := os.ReadFile(filepath.Join(work, "books", "a.md"))
	if err != nil || string(data) != "not committed yet\n" {
		t.Fatalf("work tree touched: %q %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(work, "books", "gone.md")); !os.IsNotExist(err) {
		t.Fatal("prune restored a deleted file into the work tree")
	}
	if mustSnapshot(t, r, nil); fileAt(t, r, "HEAD", "books/a.md") != "not committed yet\n" {
		t.Fatal("snapshot after prune did not commit")
	}
}

func TestPruneLeavesYoungHistoryAlone(t *testing.T) {
	r, work := newTestRepo(t)
	now := time.Now()
	writeFile(t, work, "a.md", "one\n")
	snapshotAt(t, r, now.Add(-10*24*time.Hour))
	writeFile(t, work, "a.md", "two\n")
	snapshotAt(t, r, now)
	head, _ := r.head()

	dropped, err := r.Prune(now.Add(-90*24*time.Hour), 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := r.head()
	if dropped != 0 || after != head {
		t.Fatalf("dropped = %d, head moved %v", dropped, after != head)
	}
}

func TestPruneOnlyRootOlderThanCutoff(t *testing.T) {
	r, work := newTestRepo(t)
	now := time.Now()
	writeFile(t, work, "a.md", "one\n")
	snapshotAt(t, r, now.Add(-200*24*time.Hour))
	writeFile(t, work, "a.md", "two\n")
	snapshotAt(t, r, now)
	head, _ := r.head()

	if dropped, err := r.Prune(now.Add(-90*24*time.Hour), 7*24*time.Hour); err != nil || dropped != 0 {
		t.Fatalf("dropped = %d, err = %v", dropped, err)
	}
	if after, _ := r.head(); after != head {
		t.Fatal("head moved")
	}
}

func TestPruneEmptyRepository(t *testing.T) {
	r, _ := newTestRepo(t)
	if dropped, err := r.Prune(time.Now(), 0); err != nil || dropped != 0 {
		t.Fatalf("dropped = %d, err = %v", dropped, err)
	}
}

// Each prune writes every later commit again, so one that just ran must not run again until the oldest commit has aged by
// the slack, whatever the app's own uptime is.
func TestPruneWaitsForSlack(t *testing.T) {
	r, work := newTestRepo(t)
	now := time.Now()
	day := 24 * time.Hour
	for _, age := range []int{96, 93, 50, 0} {
		writeFile(t, work, "a.md", strings.Repeat("x", age+1))
		snapshotAt(t, r, now.Add(-time.Duration(age)*day))
	}
	head, _ := r.head()

	if dropped, err := r.Prune(now.Add(-90*day), 7*day); err != nil || dropped != 0 {
		t.Fatalf("oldest commit 6 days past the cutoff: dropped = %d, err = %v", dropped, err)
	}
	if after, _ := r.head(); after != head {
		t.Fatal("head moved before the slack passed")
	}

	if dropped, err := r.Prune(now.Add(-88*day), 7*day); err != nil || dropped != 1 {
		t.Fatalf("oldest commit 8 days past the cutoff: dropped = %d, err = %v", dropped, err)
	}
	if dropped, err := r.Prune(now.Add(-87*day), 7*day); err != nil || dropped != 0 {
		t.Fatalf("a day after a prune: dropped = %d, err = %v", dropped, err)
	}
}

func noise(seed int64, size int) string {
	b := make([]byte, size)
	rand.New(rand.NewSource(seed)).Read(b)
	return string(b)
}

func packNames(t *testing.T, r *Repo) []string {
	t.Helper()
	packs, err := filepath.Glob(filepath.Join(r.gitDir, "objects", "pack", "*.pack"))
	if err != nil {
		t.Fatal(err)
	}
	return packs
}

// Commits a blob of dropped bytes that only expired commits hold, then one of kept bytes that stays.
func expiredHistory(t *testing.T, dropped, kept int) (r *Repo, blob string, prune func()) {
	t.Helper()
	r, work := newTestRepo(t)
	now := time.Now()
	day := 24 * time.Hour
	writeFile(t, work, "old.bin", noise(1, dropped))
	snapshotAt(t, r, now.Add(-120*day))
	out, err := r.run(nil, nil, "rev-parse", "HEAD:old.bin")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(work, "old.bin")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, work, "kept.bin", noise(2, kept))
	snapshotAt(t, r, now.Add(-100*day))
	writeFile(t, work, "a.md", "today")
	snapshotAt(t, r, now)
	return r, strings.TrimSpace(string(out)), func() {
		t.Helper()
		if n, err := r.Prune(now.Add(-90*day), 7*day); err != nil || n != 1 {
			t.Fatalf("dropped = %d, err = %v", n, err)
		}
		if _, err := r.run(nil, nil, "fsck", "--full", "--strict"); err != nil {
			t.Fatal(err)
		}
		if got := fileAt(t, r, "HEAD", "kept.bin"); got != noise(2, kept) {
			t.Fatal("a kept file changed")
		}
	}
}

func holds(r *Repo, blob string) bool {
	_, err := r.run(nil, nil, "cat-file", "-e", blob)
	return err == nil
}

func TestPruneDeletesLooseObjectsWithoutCopying(t *testing.T) {
	r, blob, prune := expiredHistory(t, 50_000, 500_000)
	prune()
	if holds(r, blob) {
		t.Fatal("the expired file is still stored")
	}
	if packs := packNames(t, r); len(packs) != 0 {
		t.Fatalf("prune copied the history into %v", packs)
	}
}

func TestPruneLeavesPackThatWouldFreeLittle(t *testing.T) {
	r, blob, prune := expiredHistory(t, 50_000, 500_000)
	if _, err := r.run(nil, nil, "repack", "-a", "-d", "--quiet"); err != nil {
		t.Fatal(err)
	}
	before := packNames(t, r)
	prune()
	if after := packNames(t, r); len(before) != 1 || !slices.Equal(before, after) {
		t.Fatalf("packs %v became %v", before, after)
	}
	if !holds(r, blob) {
		t.Fatal("the pack was rewritten")
	}
}

func TestPruneRepacksWhenItFreesMoreThanItWrites(t *testing.T) {
	r, blob, prune := expiredHistory(t, 500_000, 50_000)
	if _, err := r.run(nil, nil, "repack", "-a", "-d", "--quiet"); err != nil {
		t.Fatal(err)
	}
	prune()
	if holds(r, blob) {
		t.Fatal("the expired file is still stored")
	}
}
