// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksync

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/project"
)

const maxPushRetries = 5

// ProjectSyncState persists one device's sync state for one project outside biblio/ (in link-state.json).
type ProjectSyncState struct {
	ObjectID   string                    `json:"object_id"`
	ObjectName string                    `json:"object_name,omitempty"`
	LocalBase  int                       `json:"local_base"`
	LastSynced []link.FileEntry          `json:"last_synced,omitempty"`
	HashCache  map[string]HashCacheEntry `json:"hash_cache,omitempty"`
	Skipped    []SkippedFile             `json:"skipped,omitempty"`
	Conflicts  []Conflict                `json:"conflicts,omitempty"`
	LastSyncAt time.Time                 `json:"last_sync_at,omitzero"`
	LastError  string                    `json:"last_error,omitempty"`
}

// SyncResult summarizes one completed or conflict-stopped sync run.
type SyncResult struct {
	Pushed          bool          `json:"pushed"`
	Pulled          bool          `json:"pulled"`
	NewBase         int           `json:"newBase"`
	Conflicts       []Conflict    `json:"conflicts"`
	SkippedFiles    []SkippedFile `json:"skippedFiles"`
	UploadedBlobs   int           `json:"uploadedBlobs"`
	DownloadedBlobs int           `json:"downloadedBlobs"`
}

// UnresolvedBlockingConflicts checks whether any previously recorded content or binary conflicts
// still remain unresolved on disk. Delete-modify conflicts never block push.
func UnresolvedBlockingConflicts(projectDir string, prev []Conflict) []Conflict {
	biblioRoot := filepath.Join(projectDir, "biblio")
	var blocking []Conflict
	for _, c := range prev {
		switch c.Kind {
		case ConflictContent:
			data, err := os.ReadFile(filepath.Join(biblioRoot, filepath.FromSlash(c.Path)))
			if err == nil && HasConflictMarkers(data) {
				blocking = append(blocking, c)
			}
		case ConflictBinary:
			if c.TheirsPath != "" {
				if _, err := os.Lstat(filepath.Join(biblioRoot, filepath.FromSlash(c.TheirsPath))); err == nil {
					blocking = append(blocking, c)
				}
			}
		}
	}
	return blocking
}

// CheckAhead performs a lightweight server-is-ahead check for an attached project.
func CheckAhead(ctx context.Context, client *link.Client, st ProjectSyncState) (ahead bool, serverLatest int, err error) {
	if st.ObjectID == "" {
		return false, 0, errors.New("linksync: project is not attached to an object")
	}
	obj, err := client.GetObject(ctx, st.ObjectID)
	if err != nil {
		return false, 0, err
	}
	return obj.Latest > st.LocalBase, obj.Latest, nil
}

// SyncProject runs the conflict-driven pull-merge-push loop for one attached project.
func SyncProject(ctx context.Context, client *link.Client, deviceID, deviceName string, proj project.Project, st *ProjectSyncState) (SyncResult, error) {
	if st == nil || st.ObjectID == "" {
		return SyncResult{}, errors.New("linksync: project is not attached to an object")
	}
	if deviceName == "" {
		deviceName = deviceID
	}

	// Refuse to push while content markers or .theirs binary conflict copies still exist.
	if blocking := UnresolvedBlockingConflicts(proj.Path, st.Conflicts); len(blocking) > 0 {
		st.Conflicts = blocking
		return SyncResult{
			NewBase:      st.LocalBase,
			Conflicts:    blocking,
			SkippedFiles: st.Skipped,
		}, fmt.Errorf("linksync: %d unresolved conflict(s) block push", len(blocking))
	}
	st.Conflicts = nil

	res := SyncResult{
		NewBase:      st.LocalBase,
		Conflicts:    []Conflict{},
		SkippedFiles: []SkippedFile{},
	}

	for attempt := 0; attempt < maxPushRetries; attempt++ {
		scan, err := ScanBiblio(proj.Path, st.HashCache, st.LastSynced)
		if err != nil {
			st.LastError = err.Error()
			return res, err
		}
		st.HashCache = scan.Cache
		st.Skipped = scan.Skipped
		res.SkippedFiles = scan.Skipped

		obj, err := client.GetObject(ctx, st.ObjectID)
		if err != nil {
			st.LastError = err.Error()
			return res, err
		}
		if obj.Name != "" {
			st.ObjectName = obj.Name
		}

		var serverFiles []link.FileEntry
		if obj.Latest > st.LocalBase {
			pulledVer, dlCount, conflicts, err := pullAndMerge(ctx, client, proj.Path, deviceName, st, scan.Skipped)
			if err != nil {
				st.LastError = err.Error()
				return res, err
			}
			res.Pulled = true
			res.DownloadedBlobs += dlCount
			res.Conflicts = conflicts
			st.LocalBase = pulledVer.Number
			st.LastSynced = pulledVer.Files
			res.NewBase = st.LocalBase
			serverFiles = pulledVer.Files

			var blocking []Conflict
			for _, c := range conflicts {
				if c.Kind == ConflictContent || c.Kind == ConflictBinary {
					blocking = append(blocking, c)
				}
			}
			if len(blocking) > 0 {
				st.Conflicts = blocking
				st.LastSyncAt = time.Now().UTC()
				st.LastError = ""
				return res, nil
			}
			// Re-scan after writing merged tree so hashes and manifest reflect the merged disk state.
			scan, err = ScanBiblio(proj.Path, st.HashCache, st.LastSynced)
			if err != nil {
				st.LastError = err.Error()
				return res, err
			}
			st.HashCache = scan.Cache
			st.Skipped = scan.Skipped
			res.SkippedFiles = scan.Skipped
		} else if obj.Latest > 0 {
			serverFiles = st.LastSynced
		}

		// If local matches server latest (and server already has at least 1 version, or both are empty at 0), done.
		if (obj.Latest > 0 && manifestsEqual(scan.Files, serverFiles)) || (obj.Latest == 0 && len(scan.Files) == 0) {
			st.LastSyncAt = time.Now().UTC()
			st.LastError = ""
			res.NewBase = st.LocalBase
			return res, nil
		}

		// Ask server which content hashes it lacks and upload them.
		if len(scan.Files) > 0 {
			missing, err := client.MissingFiles(ctx, scan.Files)
			if err != nil {
				st.LastError = err.Error()
				return res, err
			}
			pathByHash := make(map[string]string, len(scan.Files))
			for _, f := range scan.Files {
				pathByHash[f.Hash] = f.Path
			}
			skippedSet := make(map[string]bool, len(scan.Skipped))
			for _, sk := range scan.Skipped {
				skippedSet[sk.Path] = true
			}
			for _, h := range missing {
				rel, ok := pathByHash[h]
				if !ok || skippedSet[rel] {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(proj.Path, "biblio", filepath.FromSlash(rel)))
				if err != nil {
					st.LastError = err.Error()
					return res, fmt.Errorf("linksync: reading %s for upload: %w", rel, err)
				}
				if err := client.UploadBlob(ctx, h, rel, raw); err != nil {
					st.LastError = err.Error()
					return res, err
				}
				res.UploadedBlobs++
			}
		}

		// Push new manifest version on st.LocalBase.
		pushed, _, conflicted, err := client.PushVersion(ctx, link.ObjectVersion{
			Versioned: link.Current(),
			ObjectID:  st.ObjectID,
			Number:    st.LocalBase + 1,
			Base:      st.LocalBase,
			Device:    deviceID,
			CreatedAt: time.Now().UTC(),
			Files:     scan.Files,
		})
		if err != nil {
			st.LastError = err.Error()
			return res, err
		}
		if conflicted {
			continue
		}
		st.LocalBase = pushed.Number
		st.LastSynced = pushed.Files
		st.LastSyncAt = time.Now().UTC()
		st.LastError = ""
		res.Pushed = true
		res.NewBase = pushed.Number
		return res, nil
	}

	err := errors.New("linksync: push conflict retries exhausted")
	st.LastError = err.Error()
	return res, err
}

func pullAndMerge(ctx context.Context, client *link.Client, projectDir, deviceName string, st *ProjectSyncState, skipped []SkippedFile) (link.ObjectVersion, int, []Conflict, error) {
	theirsVer, err := client.GetLatestVersion(ctx, st.ObjectID)
	if err != nil {
		return link.ObjectVersion{}, 0, nil, err
	}

	var baseFiles []link.FileEntry
	basePruned := false
	if st.LocalBase > 0 {
		bv, err := client.GetVersion(ctx, st.ObjectID, st.LocalBase)
		if err != nil {
			if link.IsStatus(err, http.StatusNotFound) {
				// Base version was pruned past the 20-version retention window.
				baseFiles = st.LastSynced
				basePruned = true
			} else {
				return link.ObjectVersion{}, 0, nil, err
			}
		} else {
			baseFiles = bv.Files
		}
	}

	scan, err := ScanBiblio(projectDir, st.HashCache, st.LastSynced)
	if err != nil {
		return link.ObjectVersion{}, 0, nil, err
	}

	skippedSet := make(map[string]bool, len(skipped))
	for _, sk := range skipped {
		skippedSet[sk.Path] = true
	}

	baseMap := indexFiles(baseFiles)
	oursMap := indexFiles(scan.Files)
	theirsMap := indexFiles(theirsVer.Files)

	// Collect all paths across base, ours, and theirs, skipping oversize files completely.
	paths := make(map[string]struct{})
	for p := range baseMap {
		if !skippedSet[p] {
			paths[p] = struct{}{}
		}
	}
	for p := range oursMap {
		if !skippedSet[p] {
			paths[p] = struct{}{}
		}
	}
	for p := range theirsMap {
		if !skippedSet[p] {
			paths[p] = struct{}{}
		}
	}

	// Only load bytes for paths that actually differ between base, ours, and theirs.
	blobCache := make(map[string][]byte)
	downloads := 0
	fetchBlob := func(hash string) ([]byte, error) {
		if b, ok := blobCache[hash]; ok {
			return b, nil
		}
		b, err := client.DownloadBlob(ctx, hash)
		if err != nil {
			return nil, err
		}
		blobCache[hash] = b
		downloads++
		return b, nil
	}

	biblioRoot := filepath.Join(projectDir, "biblio")
	baseBytes := map[string][]byte{}
	oursBytes := map[string][]byte{}
	theirsBytes := map[string][]byte{}
	oursHashes := map[string]string{}
	for p, f := range oursMap {
		oursHashes[p] = f.Hash
	}

	needMergePaths := make([]string, 0)
	for p := range paths {
		bF, hasB := baseMap[p]
		oF, hasO := oursMap[p]
		tF, hasT := theirsMap[p]
		// Fast path: hash-identical across ours and theirs, or unchanged on theirs.
		if hasO == hasT && (!hasO || oF.Hash == tF.Hash) {
			continue
		}
		if hasT == hasB && (!hasT || tF.Hash == bF.Hash) {
			continue
		}
		needMergePaths = append(needMergePaths, p)
	}
	slices.Sort(needMergePaths)

	for _, p := range needMergePaths {
		bF, hasB := baseMap[p]
		oF, hasO := oursMap[p]
		tF, hasT := theirsMap[p]

		if hasO {
			raw, err := os.ReadFile(filepath.Join(biblioRoot, filepath.FromSlash(p)))
			if err != nil {
				return link.ObjectVersion{}, downloads, nil, fmt.Errorf("linksync: reading local %s: %w", p, err)
			}
			oursBytes[p] = raw
			blobCache[oF.Hash] = raw
		}
		if hasT {
			raw, err := fetchBlob(tF.Hash)
			if err != nil {
				return link.ObjectVersion{}, downloads, nil, err
			}
			theirsBytes[p] = raw
		}
		if hasB {
			if hasO && bF.Hash == oF.Hash {
				baseBytes[p] = oursBytes[p]
			} else if hasT && bF.Hash == tF.Hash {
				baseBytes[p] = theirsBytes[p]
			} else if !basePruned {
				raw, err := fetchBlob(bF.Hash)
				if err != nil {
					if !link.IsStatus(err, http.StatusNotFound) {
						return link.ObjectVersion{}, downloads, nil, err
					}
					// Pruned base blob: omit from baseBytes so both sides conflict safely.
				} else {
					baseBytes[p] = raw
				}
			}
		}
	}

	written, deleted, conflicts := MergeTrees(baseBytes, oursBytes, theirsBytes, deviceName, fmt.Sprintf("v%d", theirsVer.Number))

	// Apply merged writes and deletions atomically, never touching skipped files.
	for p, data := range written {
		if skippedSet[p] {
			continue
		}
		// Skip rewriting when local file already has identical hash.
		if oldHash, ok := oursHashes[p]; ok && oldHash == link.HashContent(data) {
			continue
		}
		full := filepath.Join(biblioRoot, filepath.FromSlash(p))
		if err := atomicfile.Write(full, data, 0o644); err != nil {
			return link.ObjectVersion{}, downloads, nil, fmt.Errorf("linksync: writing %s: %w", p, err)
		}
		delete(st.HashCache, p)
	}
	for _, p := range deleted {
		if skippedSet[p] {
			continue
		}
		_ = os.Remove(filepath.Join(biblioRoot, filepath.FromSlash(p)))
		delete(st.HashCache, p)
	}

	return theirsVer, downloads, conflicts, nil
}

func indexFiles(files []link.FileEntry) map[string]link.FileEntry {
	m := make(map[string]link.FileEntry, len(files))
	for _, f := range files {
		m[f.Path] = f
	}
	return m
}

func manifestsEqual(a, b []link.FileEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
