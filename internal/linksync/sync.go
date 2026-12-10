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
	"sync"
	"time"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/project"
)

const (
	maxPushRetries         = 5
	defaultSyncConcurrency = 6
)

// SyncPhase identifies the current stage of a project sync run.
type SyncPhase string

const (
	PhaseScanning  SyncPhase = "scanning"
	PhasePulling   SyncPhase = "pulling"
	PhaseUploading SyncPhase = "uploading"
	PhasePushing   SyncPhase = "pushing"
	PhaseDone      SyncPhase = "done"
	PhaseError     SyncPhase = "error"
)

// SyncProgress reports live progress for one project sync.
type SyncProgress struct {
	ProjectID string    `json:"projectId"`
	Phase     SyncPhase `json:"phase"`
	Done      int       `json:"done"`
	Total     int       `json:"total"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// SyncOptions configures bounded blob transfer concurrency and progress callbacks.
type SyncOptions struct {
	Concurrency int
	OnProgress  func(SyncProgress)
}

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
	return SyncProjectWithOptions(ctx, client, deviceID, deviceName, proj, st, SyncOptions{})
}

// SyncProjectWithOptions runs SyncProject with bounded concurrent blob transfers and live progress callbacks.
func SyncProjectWithOptions(ctx context.Context, client *link.Client, deviceID, deviceName string, proj project.Project, st *ProjectSyncState, opts SyncOptions) (SyncResult, error) {
	var progMu sync.Mutex
	emit := func(phase SyncPhase, done, total int, errMsg string) {
		if opts.OnProgress == nil {
			return
		}
		progMu.Lock()
		opts.OnProgress(SyncProgress{
			ProjectID: proj.ID,
			Phase:     phase,
			Done:      done,
			Total:     total,
			Error:     errMsg,
			UpdatedAt: time.Now().UTC(),
		})
		progMu.Unlock()
	}
	fail := func(res SyncResult, err error) (SyncResult, error) {
		if st != nil {
			st.LastError = err.Error()
		}
		emit(PhaseError, 0, 0, err.Error())
		return res, err
	}

	if st == nil || st.ObjectID == "" {
		return fail(SyncResult{}, errors.New("linksync: project is not attached to an object"))
	}
	if deviceName == "" {
		deviceName = deviceID
	}

	// Refuse to push while content markers or .theirs binary conflict copies still exist.
	if blocking := UnresolvedBlockingConflicts(proj.Path, st.Conflicts); len(blocking) > 0 {
		st.Conflicts = blocking
		return fail(SyncResult{
			NewBase:      st.LocalBase,
			Conflicts:    blocking,
			SkippedFiles: st.Skipped,
		}, fmt.Errorf("linksync: %d unresolved conflict(s) block push", len(blocking)))
	}
	st.Conflicts = nil

	res := SyncResult{
		NewBase:      st.LocalBase,
		Conflicts:    []Conflict{},
		SkippedFiles: []SkippedFile{},
	}

	concurrency := opts.Concurrency
	if concurrency <= 0 {
		concurrency = defaultSyncConcurrency
	}
	biblioRoot := filepath.Join(proj.Path, "biblio")

	for attempt := 0; attempt < maxPushRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return fail(res, fmt.Errorf("linksync: %w", err))
		}
		emit(PhaseScanning, 0, 0, "")
		scan, err := ScanBiblio(proj.Path, st.HashCache, st.LastSynced)
		if err != nil {
			return fail(res, err)
		}
		st.HashCache = scan.Cache
		st.Skipped = scan.Skipped
		res.SkippedFiles = scan.Skipped

		obj, err := client.GetObject(ctx, st.ObjectID)
		if err != nil {
			return fail(res, err)
		}
		if obj.Name != "" {
			st.ObjectName = obj.Name
		}

		var serverFiles []link.FileEntry
		if obj.Latest > st.LocalBase {
			emit(PhasePulling, 0, 0, "")
			pulledVer, dlCount, conflicts, err := pullAndMerge(ctx, client, proj.Path, deviceName, st, scan.Skipped, concurrency, func(done, total int) {
				emit(PhasePulling, done, total, "")
			})
			if err != nil {
				return fail(res, err)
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
				emit(PhaseDone, 0, 0, "")
				return res, nil
			}
			// Re-scan after writing merged tree so hashes and manifest reflect the merged disk state.
			emit(PhaseScanning, 0, 0, "")
			scan, err = ScanBiblio(proj.Path, st.HashCache, st.LastSynced)
			if err != nil {
				return fail(res, err)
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
			emit(PhaseDone, 0, 0, "")
			return res, nil
		}

		// Ask server which content hashes it lacks and upload them concurrently.
		if len(scan.Files) > 0 {
			missing, err := client.MissingFiles(ctx, scan.Files)
			if err != nil {
				return fail(res, err)
			}
			pathByHash := make(map[string]string, len(scan.Files))
			for _, f := range scan.Files {
				pathByHash[f.Hash] = f.Path
			}
			skippedSet := make(map[string]bool, len(scan.Skipped))
			for _, sk := range scan.Skipped {
				skippedSet[sk.Path] = true
			}
			seen := make(map[string]bool, len(missing))
			jobs := make([]uploadJob, 0, len(missing))
			for _, h := range missing {
				if seen[h] {
					continue
				}
				rel, ok := pathByHash[h]
				if !ok || skippedSet[rel] {
					continue
				}
				seen[h] = true
				jobs = append(jobs, uploadJob{hash: h, rel: rel})
			}
			if len(jobs) > 0 {
				emit(PhaseUploading, 0, len(jobs), "")
				uploaded, err := uploadBlobs(ctx, client, biblioRoot, jobs, concurrency, func(done, total int) {
					emit(PhaseUploading, done, total, "")
				})
				res.UploadedBlobs += uploaded
				if err != nil {
					return fail(res, err)
				}
			}
		}

		// Push new manifest version on st.LocalBase.
		emit(PhasePushing, 0, 0, "")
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
			return fail(res, err)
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
		emit(PhaseDone, 0, 0, "")
		return res, nil
	}

	return fail(res, errors.New("linksync: push conflict retries exhausted"))
}

type uploadJob struct {
	hash string
	rel  string
}

func uploadBlobs(ctx context.Context, client *link.Client, biblioRoot string, jobs []uploadJob, concurrency int, onStep func(done, total int)) (int, error) {
	if len(jobs) == 0 {
		return 0, nil
	}
	workers := concurrency
	if workers <= 0 {
		workers = defaultSyncConcurrency
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}

	uploadCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobCh := make(chan uploadJob)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		uploaded int
		firstErr error
	)

	setErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		mu.Unlock()
	}

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				if uploadCtx.Err() != nil {
					return
				}
				raw, err := os.ReadFile(filepath.Join(biblioRoot, filepath.FromSlash(job.rel)))
				if err != nil {
					setErr(fmt.Errorf("linksync: reading %s for upload: %w", job.rel, err))
					return
				}
				if err := client.UploadBlob(uploadCtx, job.hash, job.rel, raw); err != nil {
					setErr(err)
					return
				}
				mu.Lock()
				uploaded++
				if onStep != nil {
					onStep(uploaded, len(jobs))
				}
				mu.Unlock()
			}
		}()
	}

dispatch:
	for _, job := range jobs {
		select {
		case <-uploadCtx.Done():
			break dispatch
		case jobCh <- job:
		}
	}
	close(jobCh)
	wg.Wait()

	if firstErr != nil {
		return uploaded, firstErr
	}
	if err := ctx.Err(); err != nil {
		return uploaded, fmt.Errorf("linksync: %w", err)
	}
	return uploaded, nil
}

type downloadJob struct {
	hash          string
	allowNotFound bool
}

func downloadBlobs(ctx context.Context, client *link.Client, jobs []downloadJob, concurrency int, onStep func(done, total int)) (map[string][]byte, int, error) {
	if len(jobs) == 0 {
		return map[string][]byte{}, 0, nil
	}
	workers := concurrency
	if workers <= 0 {
		workers = defaultSyncConcurrency
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}

	dlCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	jobCh := make(chan downloadJob)
	var (
		wg         sync.WaitGroup
		mu         sync.Mutex
		fetched    = make(map[string][]byte, len(jobs))
		completed  int
		downloaded int
		firstErr   error
	)

	setErr := func(err error) {
		mu.Lock()
		if firstErr == nil {
			firstErr = err
			cancel()
		}
		mu.Unlock()
	}

	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobCh {
				if dlCtx.Err() != nil {
					return
				}
				b, err := client.DownloadBlob(dlCtx, job.hash)
				if err != nil {
					if job.allowNotFound && link.IsStatus(err, http.StatusNotFound) {
						mu.Lock()
						completed++
						if onStep != nil {
							onStep(completed, len(jobs))
						}
						mu.Unlock()
						continue
					}
					setErr(err)
					return
				}
				mu.Lock()
				fetched[job.hash] = b
				downloaded++
				completed++
				if onStep != nil {
					onStep(completed, len(jobs))
				}
				mu.Unlock()
			}
		}()
	}

dispatch:
	for _, job := range jobs {
		select {
		case <-dlCtx.Done():
			break dispatch
		case jobCh <- job:
		}
	}
	close(jobCh)
	wg.Wait()

	if firstErr != nil {
		return fetched, downloaded, firstErr
	}
	if err := ctx.Err(); err != nil {
		return fetched, downloaded, fmt.Errorf("linksync: %w", err)
	}
	return fetched, downloaded, nil
}

func pullAndMerge(ctx context.Context, client *link.Client, projectDir, deviceName string, st *ProjectSyncState, skipped []SkippedFile, concurrency int, onDownload func(done, total int)) (link.ObjectVersion, int, []Conflict, error) {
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

	biblioRoot := filepath.Join(projectDir, "biblio")
	blobCache := make(map[string][]byte)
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

	// Read local copies first so identical hashes are served from disk without network fetches.
	for _, p := range needMergePaths {
		oF, hasO := oursMap[p]
		if !hasO {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(biblioRoot, filepath.FromSlash(p)))
		if err != nil {
			return link.ObjectVersion{}, 0, nil, fmt.Errorf("linksync: reading local %s: %w", p, err)
		}
		oursBytes[p] = raw
		blobCache[oF.Hash] = raw
	}

	// Collect unique remote blobs needed across theirs (required) and base (404-tolerant if pruned).
	dlIndex := make(map[string]int)
	dlJobs := make([]downloadJob, 0)
	queueDownload := func(hash string, allowNotFound bool) {
		if _, cached := blobCache[hash]; cached {
			return
		}
		if idx, exists := dlIndex[hash]; exists {
			if !allowNotFound {
				dlJobs[idx].allowNotFound = false
			}
			return
		}
		dlIndex[hash] = len(dlJobs)
		dlJobs = append(dlJobs, downloadJob{hash: hash, allowNotFound: allowNotFound})
	}
	for _, p := range needMergePaths {
		bF, hasB := baseMap[p]
		oF, hasO := oursMap[p]
		tF, hasT := theirsMap[p]
		if hasT {
			queueDownload(tF.Hash, false)
		}
		if hasB && !(hasO && bF.Hash == oF.Hash) && !(hasT && bF.Hash == tF.Hash) && !basePruned {
			queueDownload(bF.Hash, true)
		}
	}

	downloads := 0
	if len(dlJobs) > 0 {
		if onDownload != nil {
			onDownload(0, len(dlJobs))
		}
		fetched, dlCount, err := downloadBlobs(ctx, client, dlJobs, concurrency, onDownload)
		downloads = dlCount
		if err != nil {
			return link.ObjectVersion{}, downloads, nil, err
		}
		for h, b := range fetched {
			blobCache[h] = b
		}
	}

	for _, p := range needMergePaths {
		bF, hasB := baseMap[p]
		oF, hasO := oursMap[p]
		tF, hasT := theirsMap[p]
		if hasT {
			theirsBytes[p] = blobCache[tF.Hash]
		}
		if hasB {
			if hasO && bF.Hash == oF.Hash {
				baseBytes[p] = oursBytes[p]
			} else if hasT && bF.Hash == tF.Hash {
				baseBytes[p] = theirsBytes[p]
			} else if raw, ok := blobCache[bF.Hash]; ok {
				baseBytes[p] = raw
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
