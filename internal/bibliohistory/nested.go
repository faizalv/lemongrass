// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package bibliohistory

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// maxFileBytes is the largest file the history records. Anything above it is a dump, a log or a binary rather than a
// document, and storing each version of one costs the user's drive far more than the whole rest of the history.
const maxFileBytes = 5 << 20

// maxImageBytes is the limit for an image. The history is for knowledge, and an image a user puts in a note is
// compressed on the way in, so a larger one is a render or a raw capture.
const maxImageBytes = 1 << 20

// SVG is left out because it is text.
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".gif": true, ".bmp": true, ".ppm": true, ".tif": true,
	".tiff": true,
}

func sizeLimit(name string) int64 {
	if imageExts[strings.ToLower(filepath.Ext(name))] {
		return maxImageBytes
	}
	return maxFileBytes
}

// isCacheDir reports whether dir is marked as regenerable output, such as a Cargo target folder, by the tag file of
// https://bford.info/cachedir/. The signature is checked because the name alone does not make the tag valid.
func isCacheDir(dir string) bool {
	const signature = "Signature: 8a477f597d28d172789f06886806bc55"
	f, err := os.Open(filepath.Join(dir, "CACHEDIR.TAG"))
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, len(signature))
	_, err = io.ReadFull(f, head)
	return err == nil && string(head) == signature
}

// unrecorded lists, relative to root and with forward slashes, what below root stays out of the history: folders that
// hold a .git entry, a folder or a file, or are marked as a cache, and regular files above their size limit. It does
// not descend into those folders.
func unrecorded(root string) (folders, oversized []string) {
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if !d.Type().IsRegular() {
				return nil
			}
			if info, err := d.Info(); err == nil && info.Size() > sizeLimit(d.Name()) {
				if rel, err := filepath.Rel(root, p); err == nil {
					oversized = append(oversized, filepath.ToSlash(rel))
				}
			}
			return nil
		}
		if d.Name() == ".git" {
			return filepath.SkipDir
		}
		if p == root {
			return nil
		}
		if _, err := os.Lstat(filepath.Join(p, ".git")); err == nil || isCacheDir(p) {
			if rel, err := filepath.Rel(root, p); err == nil {
				folders = append(folders, filepath.ToSlash(rel))
			}
			return filepath.SkipDir
		}
		return nil
	})
	return folders, oversized
}

// evidenceGlobs are the task folders that hold test evidence, mostly .mp4 recordings, in active and archived tasks. A
// recording is large, binary and taken again rather than restored, so it stays out of the history.
var evidenceGlobs = []string{"scratchpad/*/evidence", "scratchpad/archive/*/evidence"}

// excludeFromHistory keeps nested repositories, build folders, evidence folders and oversized files out of the history. git add refuses an embedded
// repository with no commit checked out, which would stop every snapshot, and records one with commits as a bare
// commit id with none of its files. Tasks may legitimately keep a real repository under biblio, so they are excluded
// rather than forbidden.
func (r *Repo) excludeFromHistory() error {
	folders, oversized := unrecorded(r.workTree)
	var b strings.Builder
	for _, glob := range evidenceGlobs {
		b.WriteString("/" + glob + "/\n")
	}
	for _, rel := range folders {
		b.WriteString("/" + escapeIgnore(rel) + "/\n")
	}
	for _, rel := range oversized {
		b.WriteString("/" + escapeIgnore(rel) + "\n")
	}
	info := filepath.Join(r.gitDir, "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return fmt.Errorf("bibliohistory: %w", err)
	}
	exclude := filepath.Join(info, "exclude")
	if old, err := os.ReadFile(exclude); err != nil || !bytes.Equal(old, []byte(b.String())) {
		if err := os.WriteFile(exclude, []byte(b.String()), 0o600); err != nil {
			return fmt.Errorf("bibliohistory: %w", err)
		}
	}
	// An exclude rule does not apply to paths already in the index, such as a folder committed before a repository
	// was created inside it, evidence recorded before this rule or a file that grew past the limit, so those are
	// dropped from the index too.
	var paths []string
	for _, rel := range folders {
		paths = append(paths, ":(literal)"+rel)
	}
	for _, rel := range oversized {
		paths = append(paths, ":(literal)"+rel)
	}
	for _, glob := range evidenceGlobs {
		if found, _ := filepath.Glob(filepath.Join(r.workTree, filepath.FromSlash(glob))); len(found) > 0 {
			paths = append(paths, ":(glob)"+glob+"/**")
		}
	}
	if len(paths) == 0 {
		return nil
	}
	// Without -f git, when run inside the work tree, refuses a path whose staged content matches neither the file nor
	// the last commit, which a file that grew after an interrupted snapshot is. With --cached it still leaves the file
	// on disk. The paths go in on stdin because a folder of large files can exceed the length of a command line.
	_, err := r.run(nil, []byte(strings.Join(paths, "\x00")), "rm", "-r", "-f", "--cached", "--quiet",
		"--ignore-unmatch", "--pathspec-from-file=-", "--pathspec-file-nul")
	return err
}

// escapeIgnore makes a path match itself as a gitignore pattern, literally except for a line break.
func escapeIgnore(rel string) string {
	var b strings.Builder
	for _, c := range rel {
		switch c {
		case '\n':
			// A pattern cannot hold a line break, and ? matches any one character.
			b.WriteRune('?')
			continue
		case '\\', '*', '?', '[', ']', ' ', '!', '#':
			b.WriteRune('\\')
		}
		b.WriteRune(c)
	}
	return b.String()
}
