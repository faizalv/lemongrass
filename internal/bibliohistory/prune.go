// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package bibliohistory

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Prune drops every commit older than cutoff except the newest of them, which becomes the root, so the history still
// holds the full state at the cutoff and every change after it. It reports how many commits were dropped.
//
// It does nothing until the oldest commit is at least slack older than cutoff, because each prune writes every later
// commit again. The oldest commit's own date paces it, so restarting the app does not prune again.
//
// The later commits are rebuilt from their own trees with commit-tree rather than replayed with rebase, because rebase
// checks out into the work tree, and the work tree is the live biblio folder. Every commit is a full snapshot, so no
// merge is needed. Rewriting is safe only because the repository has no remote and nothing keeps commit ids.
func (r *Repo) Prune(cutoff time.Time, slack time.Duration) (int, error) {
	head, ok := r.head()
	if !ok {
		return 0, nil
	}
	out, err := r.run(nil, nil, "rev-list", "-1", "--before="+cutoff.UTC().Format(time.RFC3339), "HEAD")
	if err != nil {
		return 0, err
	}
	base := strings.TrimSpace(string(out))
	if base == "" {
		return 0, nil
	}
	out, err = r.run(nil, nil, "rev-list", "--count", base)
	if err != nil {
		return 0, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("bibliohistory: counting commits: %w", err)
	}
	if n <= 1 {
		return 0, nil
	}

	out, err = r.run(nil, nil, "rev-list", "--max-parents=0", base)
	if err != nil {
		return 0, err
	}
	oldest, err := r.commitTime(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, err
	}
	if oldest.After(cutoff.Add(-slack)) {
		return 0, nil
	}

	out, err = r.run(nil, nil, "rev-list", "--reverse", base+"..HEAD")
	if err != nil {
		return 0, err
	}
	commits := append([]string{base}, strings.Fields(string(out))...)
	parent := ""
	for _, c := range commits {
		if parent, err = r.recommit(c, parent); err != nil {
			return 0, err
		}
	}
	if _, err := r.run(nil, nil, "update-ref", "HEAD", parent, head); err != nil {
		return 0, err
	}
	if _, err := r.run(nil, nil, "reflog", "expire", "--expire=now", "--all"); err != nil {
		return 0, err
	}
	if err := r.freeSpace(); err != nil {
		return 0, err
	}
	return n - 1, nil
}

// freeSpace removes what no commit holds any more while writing as little as it can, since a history can be many
// gigabytes. Objects in files of their own are only deleted. Those inside a pack can only go by copying everything
// else into a new one, so that waits until it frees at least as much as it writes.
func (r *Repo) freeSpace() error {
	if _, err := r.run(nil, nil, "prune", "--expire=now"); err != nil {
		return err
	}
	packs, err := filepath.Glob(filepath.Join(r.gitDir, "objects", "pack", "*.pack"))
	if err != nil || len(packs) == 0 {
		return err
	}
	all, err := r.run(nil, nil, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objectsize:disk)")
	if err != nil {
		return err
	}
	var total int64
	for _, field := range strings.Fields(string(all)) {
		size, err := strconv.ParseInt(field, 10, 64)
		if err != nil {
			return fmt.Errorf("bibliohistory: object size: %w", err)
		}
		total += size
	}
	out, err := r.run(nil, nil, "rev-list", "--disk-usage", "--objects", "--indexed-objects", "--all")
	if err != nil {
		return err
	}
	kept, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return fmt.Errorf("bibliohistory: history size: %w", err)
	}
	if total-kept < kept {
		return nil
	}
	_, err = r.run(nil, nil, "gc", "--quiet", "--prune=now")
	return err
}

// Rebuilds commit c on parent, or as a root when parent is empty, keeping its tree, message and dates.
func (r *Repo) recommit(c, parent string) (string, error) {
	out, err := r.run(nil, nil, "log", "-1", "--format=%aI%x00%cI%x00%B", c)
	if err != nil {
		return "", err
	}
	meta := strings.SplitN(string(out), "\x00", 3)
	if len(meta) != 3 {
		return "", fmt.Errorf("bibliohistory: reading commit %s", c)
	}
	args := []string{"commit-tree", c + "^{tree}"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	args = append(args, "-F", "-")
	env := []string{"GIT_AUTHOR_DATE=" + meta[0], "GIT_COMMITTER_DATE=" + meta[1]}
	out, err = r.run(env, []byte(strings.TrimRight(meta[2], "\n")+"\n"), args...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}
