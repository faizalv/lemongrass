// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksync

import (
	"bytes"
	"fmt"
	"path"
	"slices"
	"strings"
)

const binarySniffBytes = 8000

// ConflictKind names the three conflict categories in link_agreement/objects_and_sync.md.
type ConflictKind string

const (
	ConflictContent      ConflictKind = "content"
	ConflictBinary       ConflictKind = "binary"
	ConflictDeleteModify ConflictKind = "delete-modify"
)

// Conflict describes one merge conflict reported to the user.
type Conflict struct {
	Path       string       `json:"path"`
	Kind       ConflictKind `json:"kind"`
	TheirsPath string       `json:"theirsPath,omitempty"`
}

// IsBinary detects a binary file by checking for a NUL byte in the first 8000 bytes.
func IsBinary(data []byte) bool {
	return bytes.IndexByte(data[:min(len(data), binarySniffBytes)], 0) >= 0
}

// HasConflictMarkers reports whether data contains unresolved 3-way conflict marker lines.
func HasConflictMarkers(data []byte) bool {
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if bytes.HasPrefix(line, []byte("<<<<<<< ")) || bytes.HasPrefix(line, []byte(">>>>>>> ")) {
			return true
		}
	}
	return false
}

// TheirsPath chooses <stem>.theirs<ext> (or -2, -3 when taken) beside relPath.
func TheirsPath(relPath string, taken func(string) bool) string {
	dir := path.Dir(relPath)
	base := path.Base(relPath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	// A dotfile with no other dot has ext == base; treat whole name as stem.
	if stem == "" {
		stem = base
		ext = ""
	}
	for i := 1; ; i++ {
		var name string
		if i == 1 {
			name = stem + ".theirs" + ext
		} else {
			name = fmt.Sprintf("%s.theirs-%d%s", stem, i, ext)
		}
		cand := name
		if dir != "." && dir != "" {
			cand = dir + "/" + name
		}
		if taken == nil || !taken(cand) {
			return cand
		}
	}
}

// splitLines keeps each line's exact ending (\r\n, \n, or none on final line) byte for byte.
func splitLines(data []byte) []string {
	if len(data) == 0 {
		return nil
	}
	var lines []string
	start := 0
	for i := 0; i < len(data); i++ {
		if data[i] == '\n' {
			lines = append(lines, string(data[start:i+1]))
			start = i + 1
		}
	}
	if start < len(data) {
		lines = append(lines, string(data[start:]))
	}
	return lines
}

type editHunk struct {
	aStart, aEnd int
	bStart, bEnd int
}

// myersDiff computes the shortest edit script from a to b using Myers O(ND) algorithm
// and returns contiguous change hunks.
func myersDiff(a, b []string) []editHunk {
	n, m := len(a), len(b)
	maxD := n + m
	if maxD == 0 {
		return nil
	}
	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, min(maxD+1, 64))

	foundD := 0
	for d := 0; d <= maxD; d++ {
		snap := make([]int, len(v))
		copy(snap, v)
		trace = append(trace, snap)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
				x = v[k+1+offset]
			} else {
				x = v[k-1+offset] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[k+offset] = x
			if x >= n && y >= m {
				foundD = d
				goto backtrack
			}
		}
	}

backtrack:
	type step struct {
		op byte // '=', '-', '+'
	}
	steps := make([]step, 0, n+m)
	x, y := n, m
	for d := foundD; d > 0; d-- {
		prev := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[k-1+offset] < prev[k+1+offset]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevK+offset]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			steps = append(steps, step{'='})
			x--
			y--
		}
		if x == prevX {
			steps = append(steps, step{'+'})
			y--
		} else {
			steps = append(steps, step{'-'})
			x--
		}
	}
	for x > 0 && y > 0 {
		steps = append(steps, step{'='})
		x--
		y--
	}
	slices.Reverse(steps)

	var hunks []editHunk
	ai, bi := 0, 0
	i := 0
	for i < len(steps) {
		if steps[i].op == '=' {
			ai++
			bi++
			i++
			continue
		}
		aStart, bStart := ai, bi
		for i < len(steps) && steps[i].op != '=' {
			switch steps[i].op {
			case '-':
				ai++
			case '+':
				bi++
			}
			i++
		}
		hunks = append(hunks, editHunk{aStart: aStart, aEnd: ai, bStart: bStart, bEnd: bi})
	}
	return hunks
}

// MergeText performs a three-way line merge of ours and theirs against base.
// Overlapping or adjacent edits conflict (unless identical on both sides), and line endings are preserved byte for byte.
func MergeText(base, ours, theirs []byte, oursLabel, theirsLabel string) ([]byte, bool) {
	if bytes.Equal(ours, theirs) {
		return slices.Clone(ours), false
	}
	if bytes.Equal(base, ours) {
		return slices.Clone(theirs), false
	}
	if bytes.Equal(base, theirs) {
		return slices.Clone(ours), false
	}
	if oursLabel == "" {
		oursLabel = "ours"
	}
	if theirsLabel == "" {
		theirsLabel = "theirs"
	}

	baseLines := splitLines(base)
	oursLines := splitLines(ours)
	theirsLines := splitLines(theirs)

	oHunks := myersDiff(baseLines, oursLines)
	tHunks := myersDiff(baseLines, theirsLines)

	nl := detectNewline(base, ours, theirs)
	var out strings.Builder
	conflict := false

	pos := 0
	oi, ti := 0, 0
	for oi < len(oHunks) || ti < len(tHunks) {
		var oh, th editHunk
		hasO := oi < len(oHunks)
		hasT := ti < len(tHunks)
		if hasO {
			oh = oHunks[oi]
		}
		if hasT {
			th = tHunks[ti]
		}

		// Take non-touching hunk strictly earlier on one side.
		if hasO && (!hasT || oh.aEnd < th.aStart) {
			writeRange(&out, baseLines, pos, oh.aStart)
			writeRange(&out, oursLines, oh.bStart, oh.bEnd)
			pos = oh.aEnd
			oi++
			continue
		}
		if hasT && (!hasO || th.aEnd < oh.aStart) {
			writeRange(&out, baseLines, pos, th.aStart)
			writeRange(&out, theirsLines, th.bStart, th.bEnd)
			pos = th.aEnd
			ti++
			continue
		}

		// Overlapping or adjacent hunks: expand span until both sides clear each other.
		spanStart := min(oh.aStart, th.aStart)
		spanEnd := max(oh.aEnd, th.aEnd)
		oEndIdx := oi + 1
		tEndIdx := ti + 1
		for {
			expanded := false
			for oEndIdx < len(oHunks) && oHunks[oEndIdx].aStart <= spanEnd {
				if oHunks[oEndIdx].aEnd > spanEnd {
					spanEnd = oHunks[oEndIdx].aEnd
				}
				oEndIdx++
				expanded = true
			}
			for tEndIdx < len(tHunks) && tHunks[tEndIdx].aStart <= spanEnd {
				if tHunks[tEndIdx].aEnd > spanEnd {
					spanEnd = tHunks[tEndIdx].aEnd
				}
				tEndIdx++
				expanded = true
			}
			if !expanded {
				break
			}
		}

		writeRange(&out, baseLines, pos, spanStart)
		oursChunk := applyHunksToSpan(baseLines, oursLines, spanStart, spanEnd, oHunks[oi:oEndIdx])
		theirsChunk := applyHunksToSpan(baseLines, theirsLines, spanStart, spanEnd, tHunks[ti:tEndIdx])
		if oursChunk == theirsChunk {
			out.WriteString(oursChunk)
		} else {
			conflict = true
			out.WriteString("<<<<<<< " + oursLabel + nl)
			out.WriteString(oursChunk)
			if oursChunk != "" && !strings.HasSuffix(oursChunk, "\n") {
				out.WriteString(nl)
			}
			out.WriteString("=======" + nl)
			out.WriteString(theirsChunk)
			if theirsChunk != "" && !strings.HasSuffix(theirsChunk, "\n") {
				out.WriteString(nl)
			}
			out.WriteString(">>>>>>> " + theirsLabel + nl)
		}
		pos = spanEnd
		oi = oEndIdx
		ti = tEndIdx
	}
	writeRange(&out, baseLines, pos, len(baseLines))
	return []byte(out.String()), conflict
}

func writeRange(b *strings.Builder, lines []string, start, end int) {
	for i := start; i < end; i++ {
		b.WriteString(lines[i])
	}
}

func applyHunksToSpan(baseLines, sideLines []string, spanStart, spanEnd int, hunks []editHunk) string {
	var b strings.Builder
	p := spanStart
	for _, h := range hunks {
		writeRange(&b, baseLines, p, h.aStart)
		writeRange(&b, sideLines, h.bStart, h.bEnd)
		p = h.aEnd
	}
	writeRange(&b, baseLines, p, spanEnd)
	return b.String()
}

func detectNewline(samples ...[]byte) string {
	for _, s := range samples {
		if idx := bytes.IndexByte(s, '\n'); idx >= 0 {
			if idx > 0 && s[idx-1] == '\r' {
				return "\r\n"
			}
			return "\n"
		}
	}
	return "\n"
}

// MergeTrees merges two file trees against base according to link_agreement/objects_and_sync.md.
// Returns files to write/keep (relative path -> bytes), paths deleted, and any conflicts.
func MergeTrees(base, ours, theirs map[string][]byte, oursLabel, theirsLabel string) (written map[string][]byte, deleted []string, conflicts []Conflict) {
	allPaths := make(map[string]struct{}, len(base)+len(ours)+len(theirs))
	for p := range base {
		allPaths[p] = struct{}{}
	}
	for p := range ours {
		allPaths[p] = struct{}{}
	}
	for p := range theirs {
		allPaths[p] = struct{}{}
	}
	sorted := make([]string, 0, len(allPaths))
	for p := range allPaths {
		sorted = append(sorted, p)
	}
	slices.Sort(sorted)

	written = make(map[string][]byte)
	taken := make(map[string]bool, len(allPaths))
	for p := range allPaths {
		taken[p] = true
	}

	for _, p := range sorted {
		bData, hasB := base[p]
		oData, hasO := ours[p]
		tData, hasT := theirs[p]

		oSameAsB := hasO == hasB && (!hasO || bytes.Equal(oData, bData))
		tSameAsB := hasT == hasB && (!hasT || bytes.Equal(tData, bData))
		bothSame := hasO == hasT && (!hasO || bytes.Equal(oData, tData))

		switch {
		case bothSame:
			if hasO {
				written[p] = slices.Clone(oData)
			} else if hasB {
				deleted = append(deleted, p)
			}
		case oSameAsB:
			// Only theirs changed (modify, add, or delete).
			if hasT {
				written[p] = slices.Clone(tData)
			} else {
				deleted = append(deleted, p)
			}
		case tSameAsB:
			// Only ours changed (modify, add, or delete).
			if hasO {
				written[p] = slices.Clone(oData)
			} else {
				deleted = append(deleted, p)
			}
		case !hasO && hasT:
			// Delete-modify conflict: ours deleted, theirs modified -> keep theirs, report without blocking.
			written[p] = slices.Clone(tData)
			conflicts = append(conflicts, Conflict{Path: p, Kind: ConflictDeleteModify})
		case hasO && !hasT:
			// Delete-modify conflict: theirs deleted, ours modified -> keep ours, report without blocking.
			written[p] = slices.Clone(oData)
			conflicts = append(conflicts, Conflict{Path: p, Kind: ConflictDeleteModify})
		default:
			// Both sides present and modified differently.
			if IsBinary(oData) || IsBinary(tData) || (hasB && IsBinary(bData)) {
				written[p] = slices.Clone(oData)
				tp := TheirsPath(p, func(c string) bool { return taken[c] })
				taken[tp] = true
				written[tp] = slices.Clone(tData)
				conflicts = append(conflicts, Conflict{Path: p, Kind: ConflictBinary, TheirsPath: tp})
			} else {
				merged, hasConf := MergeText(bData, oData, tData, oursLabel, theirsLabel)
				written[p] = merged
				if hasConf {
					conflicts = append(conflicts, Conflict{Path: p, Kind: ConflictContent})
				}
			}
		}
	}
	return written, deleted, conflicts
}
