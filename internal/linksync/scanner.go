// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksync

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/faizalv/lemongrass/internal/link"
)

// racyWindow guards against coarse filesystem mtime ticks (same-size edits within the same tick).
const racyWindow = 2 * time.Second

// HashCacheEntry caches a file's SHA-256 by its size and nanosecond mtime.
type HashCacheEntry struct {
	Size        int64  `json:"size"`
	ModTimeNano int64  `json:"mod_time_nano"`
	CachedNano  int64  `json:"cached_nano,omitempty"`
	Hash        string `json:"hash"`
}

// SkippedFile names a file under biblio/ skipped because it exceeds the 50 MiB object limit.
type SkippedFile struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// ScanResult is the output of ScanBiblio.
type ScanResult struct {
	Files   []link.FileEntry
	Skipped []SkippedFile
	Cache   map[string]HashCacheEntry
}

// ScanBiblio walks <projectDir>/biblio/ (including biblio/mailbox/), excluding symlinks and nested
// git repositories. Files larger than 50 MiB are never read, are reported in Skipped, and keep
// their lastSynced manifest entry when synced previously so other devices never delete them.
func ScanBiblio(projectDir string, prevCache map[string]HashCacheEntry, lastSynced []link.FileEntry) (ScanResult, error) {
	biblioRoot := filepath.Join(projectDir, "biblio")
	info, err := os.Lstat(biblioRoot)
	if os.IsNotExist(err) {
		return ScanResult{Files: []link.FileEntry{}, Skipped: []SkippedFile{}, Cache: map[string]HashCacheEntry{}}, nil
	}
	if err != nil {
		return ScanResult{}, fmt.Errorf("linksync: stating biblio: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return ScanResult{Files: []link.FileEntry{}, Skipped: []SkippedFile{}, Cache: map[string]HashCacheEntry{}}, nil
	}

	lastByPath := make(map[string]link.FileEntry, len(lastSynced))
	for _, f := range lastSynced {
		lastByPath[f.Path] = f
	}

	nextCache := make(map[string]HashCacheEntry, len(prevCache))
	files := make([]link.FileEntry, 0)
	skipped := make([]SkippedFile, 0)
	scanNow := time.Now().UnixNano()

	var walk func(dir, relPrefix string) error
	walk = func(dir, relPrefix string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("linksync: reading %s: %w", dir, err)
		}
		for _, e := range entries {
			name := e.Name()
			if name == ".git" {
				continue
			}
			// Never follow symlinks.
			if e.Type()&os.ModeSymlink != 0 {
				continue
			}
			full := filepath.Join(dir, name)
			rel := name
			if relPrefix != "" {
				rel = relPrefix + "/" + name
			}
			if e.Type()&os.ModeType == os.ModeDir {
				// Skip any folder that is its own git repository.
				if _, err := os.Lstat(filepath.Join(full, ".git")); err == nil {
					continue
				}
				if err := walk(full, rel); err != nil {
					return err
				}
				continue
			}
			if !e.Type().IsRegular() {
				continue
			}
			if err := link.ValidPath(rel); err != nil {
				continue
			}
			fi, err := os.Lstat(full)
			if err != nil || fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() {
				continue
			}
			size := fi.Size()
			if size > link.MaxObjectFileSize {
				skipped = append(skipped, SkippedFile{Path: rel, Size: size})
				if prev, ok := lastByPath[rel]; ok {
					files = append(files, prev)
				}
				continue
			}
			mtime := fi.ModTime().UnixNano()
			var hash string
			cached, ok := prevCache[rel]
			cacheSafe := ok && cached.Size == size && cached.ModTimeNano == mtime && link.ValidHash(cached.Hash) &&
				(cached.CachedNano == 0 || cached.CachedNano-mtime >= int64(racyWindow))
			if cacheSafe {
				hash = cached.Hash
			} else {
				h, err := hashFile(full)
				if err != nil {
					return fmt.Errorf("linksync: hashing %s: %w", rel, err)
				}
				hash = h
			}
			nextCache[rel] = HashCacheEntry{Size: size, ModTimeNano: mtime, CachedNano: scanNow, Hash: hash}
			files = append(files, link.FileEntry{Path: rel, Hash: hash, Size: size})
		}
		return nil
	}

	if err := walk(biblioRoot, ""); err != nil {
		return ScanResult{}, err
	}
	slices.SortFunc(files, func(a, b link.FileEntry) int {
		return strings.Compare(a.Path, b.Path)
	})
	slices.SortFunc(skipped, func(a, b SkippedFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return ScanResult{Files: files, Skipped: skipped, Cache: nextCache}, nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
