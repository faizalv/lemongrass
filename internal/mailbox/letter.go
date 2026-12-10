// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	LetterFormatVersion  = 1
	MaxMailSize          = 25 << 20 // 25 MiB compressed
	MaxManifestSize      = 64 << 10 // 64 KiB uncompressed
	MaxUncompressedTotal = 50 << 20 // 50 MiB total uncompressed parts
	MaxImageSize         = 5 << 20  // 5 MiB per image
	MaxLetterParts       = 100
	MaxPartNameBytes     = 256
	MaxTitleBytes        = 200
	MaxSummaryBytes      = 200
	MaxIntentBytes       = 1000
	FallbackTitleMax     = 100
	ReadCap              = 16 * 1024
	MaxReplyBytes        = 48 * 1024
)

var (
	zipMagic      = []byte{'P', 'K', 0x03, 0x04}
	allowedImages = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
)

const (
	biblioDir      = "biblio"
	lawsIndex      = "summary.md"
	handoverIndex  = "whiteboard.md"
	maxTaskDepth   = 4
	maxEntityFiles = 200
)

// LetterManifest is the wire manifest.json inside a v1 ZIP letter bundle.
type LetterManifest struct {
	V      int          `json:"v"`
	Type   string       `json:"type,omitempty"`
	Title  string       `json:"title"`
	Intent string       `json:"intent"`
	Parts  []LetterPart `json:"parts"`
}

// LetterPart describes one part in a packed v1 letter.
type LetterPart struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	MediaType string `json:"media_type"`
	Summary   string `json:"summary"`
	Size      int64  `json:"size"`
}

// DraftManifest is the author-facing manifest.json written under biblio/mailbox/out/<draft>/.
type DraftManifest struct {
	V         int           `json:"v"`
	Type      string        `json:"type,omitempty"`
	To        string        `json:"to,omitempty"`
	Title     string        `json:"title"`
	Intent    string        `json:"intent"`
	InReplyTo string        `json:"in_reply_to,omitempty"`
	Parts     []DraftPart   `json:"parts,omitempty"`
	Entities  []DraftEntity `json:"entities,omitempty"`
}

// DraftPart references a file inside the draft folder.
type DraftPart struct {
	Name    string `json:"name"`
	Summary string `json:"summary"`
}

// DraftEntity points to a project biblio entity whose files are copied into the letter on pack.
type DraftEntity struct {
	Kind string `json:"kind"` // "book", "task", "law", "handover"
	Name string `json:"name"`
}

// ParsedLetter holds a validated v1 letter manifest and its part payloads.
type ParsedLetter struct {
	Manifest LetterManifest
	Data     map[string][]byte
	Plain    bool
}

// ValidPartName validates a letter part name against the reader mail standard.
func ValidPartName(name string) error {
	if name == "" || len(name) > MaxPartNameBytes {
		return fmt.Errorf("mailbox: part name %q must be 1..%d bytes", name, MaxPartNameBytes)
	}
	if name == "manifest.json" {
		return errors.New("mailbox: part name cannot be manifest.json")
	}
	if strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") {
		return fmt.Errorf("mailbox: invalid part name %q", name)
	}
	for seg := range strings.SplitSeq(name, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") {
			return fmt.Errorf("mailbox: invalid segment %q in part name %q", seg, name)
		}
	}
	return nil
}

// ValidateManifest checks all structural rules on a LetterManifest.
func ValidateManifest(m LetterManifest) error {
	if m.V != LetterFormatVersion {
		return fmt.Errorf("mailbox: unsupported letter manifest version %d", m.V)
	}
	switch m.Type {
	case "", "handover", "question":
	default:
		return fmt.Errorf("mailbox: unknown letter type %q", m.Type)
	}
	if err := validateSingleLine("title", m.Title, MaxTitleBytes); err != nil {
		return err
	}
	if err := validateTextField("intent", m.Intent, MaxIntentBytes); err != nil {
		return err
	}
	if len(m.Parts) < 1 || len(m.Parts) > MaxLetterParts {
		return fmt.Errorf("mailbox: letter must have 1..%d parts, got %d", MaxLetterParts, len(m.Parts))
	}
	seen := make(map[string]struct{}, len(m.Parts))
	var total int64
	hasHandover := false
	hasQuestion := false
	for _, p := range m.Parts {
		if err := ValidPartName(p.Name); err != nil {
			return err
		}
		if _, dup := seen[p.Name]; dup {
			return fmt.Errorf("mailbox: duplicate part name %q", p.Name)
		}
		seen[p.Name] = struct{}{}
		switch p.Kind {
		case "text":
			if p.MediaType != "text/markdown" && p.MediaType != "text/plain" {
				return fmt.Errorf("mailbox: invalid text media_type %q for %q", p.MediaType, p.Name)
			}
			if p.Name == "handover.md" {
				hasHandover = true
			}
			if p.Name == "question.md" {
				hasQuestion = true
			}
		case "image":
			if !slices.Contains(allowedImages, p.MediaType) {
				return fmt.Errorf("mailbox: invalid image media_type %q for %q", p.MediaType, p.Name)
			}
			if p.Size > MaxImageSize {
				return fmt.Errorf("mailbox: image %q exceeds %d bytes", p.Name, MaxImageSize)
			}
		default:
			return fmt.Errorf("mailbox: invalid part kind %q for %q", p.Kind, p.Name)
		}
		if err := validateSingleLine("part summary", p.Summary, MaxSummaryBytes); err != nil {
			return err
		}
		if p.Size < 0 {
			return fmt.Errorf("mailbox: negative size for part %q", p.Name)
		}
		total += p.Size
		if total > MaxUncompressedTotal {
			return fmt.Errorf("mailbox: total uncompressed parts exceed %d bytes", MaxUncompressedTotal)
		}
	}
	if m.Type == "handover" && !hasHandover {
		return errors.New("mailbox: handover letter requires text part handover.md")
	}
	if m.Type == "question" && !hasQuestion {
		return errors.New("mailbox: question letter requires text part question.md")
	}
	return nil
}

func validateSingleLine(field, val string, maxBytes int) error {
	if strings.TrimSpace(val) == "" {
		return fmt.Errorf("mailbox: %s is empty", field)
	}
	if len(val) > maxBytes {
		return fmt.Errorf("mailbox: %s exceeds %d bytes", field, maxBytes)
	}
	if strings.ContainsAny(val, "\r\n") {
		return fmt.Errorf("mailbox: %s must be a single line", field)
	}
	if !utf8.ValidString(val) || strings.ContainsRune(val, 0) {
		return fmt.Errorf("mailbox: %s must be valid UTF-8 without NUL", field)
	}
	return nil
}

func validateTextField(field, val string, maxBytes int) error {
	if strings.TrimSpace(val) == "" {
		return fmt.Errorf("mailbox: %s is empty", field)
	}
	if len(val) > maxBytes {
		return fmt.Errorf("mailbox: %s exceeds %d bytes", field, maxBytes)
	}
	if !utf8.ValidString(val) || strings.ContainsRune(val, 0) {
		return fmt.Errorf("mailbox: %s must be valid UTF-8 without NUL", field)
	}
	return nil
}

// ParseLetter parses and strictly validates either a v1 ZIP bundle or a plain UTF-8 fallback letter.
func ParseLetter(raw []byte) (*ParsedLetter, error) {
	if len(raw) == 0 {
		return nil, errors.New("mailbox: letter payload is empty")
	}
	if len(raw) > MaxMailSize {
		return nil, fmt.Errorf("mailbox: letter payload exceeds %d bytes", MaxMailSize)
	}
	if bytes.HasPrefix(raw, zipMagic) {
		return parseZipLetter(raw)
	}
	return parsePlainLetter(raw)
}

func parsePlainLetter(raw []byte) (*ParsedLetter, error) {
	if !utf8.Valid(raw) || bytes.IndexByte(raw, 0) >= 0 {
		return nil, errors.New("mailbox: plain letter must be valid UTF-8 without NUL bytes")
	}
	title := extractPlainTitle(raw)
	part := LetterPart{
		Name:      "letter.md",
		Kind:      "text",
		MediaType: "text/markdown",
		Summary:   "Full letter text",
		Size:      int64(len(raw)),
	}
	m := LetterManifest{
		V:      LetterFormatVersion,
		Title:  title,
		Parts:  []LetterPart{part},
	}
	copied := slices.Clone(raw)
	return &ParsedLetter{
		Manifest: m,
		Data:     map[string][]byte{"letter.md": copied},
		Plain:    true,
	}, nil
}

func extractPlainTitle(raw []byte) string {
	for line := range strings.SplitSeq(string(raw), "\n") {
		s := strings.TrimSpace(strings.TrimRight(line, "\r"))
		if s == "" {
			continue
		}
		s = strings.TrimSpace(strings.TrimLeft(s, "#"))
		if s == "" {
			continue
		}
		return truncateUTF8(s, FallbackTitleMax)
	}
	return "Letter"
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	i := maxBytes
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	if i == 0 {
		return "Letter"
	}
	return s[:i]
}

func parseZipLetter(raw []byte) (*ParsedLetter, error) {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("mailbox: opening letter zip: %w", err)
	}
	entries := make(map[string]*zip.File, len(zr.File))
	for _, f := range zr.File {
		mode := f.Mode()
		if mode&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("mailbox: zip entry %q is a symlink", f.Name)
		}
		if f.FileInfo().IsDir() || strings.HasSuffix(f.Name, "/") {
			return nil, fmt.Errorf("mailbox: zip contains directory entry %q", f.Name)
		}
		if mode&fs.ModeType != 0 {
			return nil, fmt.Errorf("mailbox: zip entry %q has special file mode", f.Name)
		}
		if _, dup := entries[f.Name]; dup {
			return nil, fmt.Errorf("mailbox: zip has duplicate entry %q", f.Name)
		}
		entries[f.Name] = f
	}
	mf, ok := entries["manifest.json"]
	if !ok {
		return nil, errors.New("mailbox: letter zip missing manifest.json")
	}
	manifestBytes, err := readZipBounded(mf, MaxManifestSize)
	if err != nil {
		return nil, fmt.Errorf("mailbox: reading manifest.json: %w", err)
	}
	var manifest LetterManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return nil, fmt.Errorf("mailbox: parsing manifest.json: %w", err)
	}
	if err := ValidateManifest(manifest); err != nil {
		return nil, err
	}
	if len(entries) != len(manifest.Parts)+1 {
		return nil, errors.New("mailbox: letter zip contains extra or missing entries")
	}
	data := make(map[string][]byte, len(manifest.Parts))
	var total int64
	for _, p := range manifest.Parts {
		zf, ok := entries[p.Name]
		if !ok {
			return nil, fmt.Errorf("mailbox: letter zip missing part %q", p.Name)
		}
		limit := MaxUncompressedTotal - total
		if p.Kind == "image" && limit > MaxImageSize {
			limit = MaxImageSize
		}
		b, err := readZipBounded(zf, limit)
		if err != nil {
			return nil, fmt.Errorf("mailbox: reading part %q: %w", p.Name, err)
		}
		if int64(len(b)) != p.Size {
			return nil, fmt.Errorf("mailbox: part %q size mismatch: got %d, manifest says %d", p.Name, len(b), p.Size)
		}
		if err := verifyPartContent(p, b); err != nil {
			return nil, err
		}
		total += int64(len(b))
		data[p.Name] = b
	}
	return &ParsedLetter{Manifest: manifest, Data: data}, nil
}

func readZipBounded(f *zip.File, limit int64) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("entry exceeds limit of %d bytes", limit)
	}
	return b, nil
}

func verifyPartContent(p LetterPart, b []byte) error {
	switch p.Kind {
	case "text":
		if !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
			return fmt.Errorf("mailbox: text part %q is not valid UTF-8 without NUL", p.Name)
		}
		return nil
	case "image":
		if len(b) > MaxImageSize {
			return fmt.Errorf("mailbox: image part %q exceeds %d bytes", p.Name, MaxImageSize)
		}
		sniffed := http.DetectContentType(b[:min(len(b), 512)])
		if sniffed != p.MediaType {
			return fmt.Errorf("mailbox: image part %q sniffed as %q, declared %q", p.Name, sniffed, p.MediaType)
		}
		return nil
	default:
		return fmt.Errorf("mailbox: unknown part kind %q", p.Kind)
	}
}

// PackDraft validates a draft folder under <projectDir>/biblio/mailbox/out/<draft>/,
// copies any referenced biblio entities into it, and packs the result into a v1 ZIP bundle.
func PackDraft(projectDir, draftDir string) ([]byte, LetterManifest, DraftManifest, error) {
	if err := ensureRealSubpath(projectDir, draftDir); err != nil {
		return nil, LetterManifest{}, DraftManifest{}, err
	}
	manifestPath := filepath.Join(draftDir, "manifest.json")
	if err := ensureRegularNoSymlink(draftDir, "manifest.json"); err != nil {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: draft manifest.json: %w", err)
	}
	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: reading draft manifest: %w", err)
	}
	if len(rawManifest) > MaxManifestSize {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: draft manifest exceeds %d bytes", MaxManifestSize)
	}
	var dm DraftManifest
	if err := json.Unmarshal(rawManifest, &dm); err != nil {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: parsing draft manifest: %w", err)
	}
	if dm.V == 0 {
		dm.V = LetterFormatVersion
	}
	if dm.V != LetterFormatVersion {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: unsupported draft version %d", dm.V)
	}
	if dm.InReplyTo != "" && !ValidMailID(dm.InReplyTo) {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: invalid in_reply_to %q", dm.InReplyTo)
	}

	type packedEntry struct {
		part LetterPart
		data []byte
	}
	var entries []packedEntry
	seen := make(map[string]struct{})
	var total int64

	addPart := func(name, summary string, data []byte) error {
		if err := ValidPartName(name); err != nil {
			return err
		}
		if _, dup := seen[name]; dup {
			return fmt.Errorf("mailbox: duplicate part %q", name)
		}
		if len(entries) >= MaxLetterParts {
			return fmt.Errorf("mailbox: draft exceeds %d parts", MaxLetterParts)
		}
		kind, mediaType, err := classifyPartBytes(name, data)
		if err != nil {
			return err
		}
		total += int64(len(data))
		if total > MaxUncompressedTotal {
			return fmt.Errorf("mailbox: draft uncompressed parts exceed %d bytes", MaxUncompressedTotal)
		}
		part := LetterPart{
			Name:      name,
			Kind:      kind,
			MediaType: mediaType,
			Summary:   summary,
			Size:      int64(len(data)),
		}
		if err := verifyPartContent(part, data); err != nil {
			return err
		}
		seen[name] = struct{}{}
		entries = append(entries, packedEntry{part: part, data: data})
		return nil
	}

	for _, dp := range dm.Parts {
		if err := ValidPartName(dp.Name); err != nil {
			return nil, LetterManifest{}, DraftManifest{}, err
		}
		if err := ensureRegularNoSymlink(draftDir, dp.Name); err != nil {
			return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: draft part %q: %w", dp.Name, err)
		}
		data, err := os.ReadFile(filepath.Join(draftDir, filepath.FromSlash(dp.Name)))
		if err != nil {
			return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: reading draft part %q: %w", dp.Name, err)
		}
		if err := addPart(dp.Name, dp.Summary, data); err != nil {
			return nil, LetterManifest{}, DraftManifest{}, err
		}
	}

	// Copy referenced biblio entities into the packed letter.
	biblioRoot := filepath.Join(projectDir, biblioDir)
	for _, ent := range dm.Entities {
		copied, err := loadEntityParts(biblioRoot, ent)
		if err != nil {
			return nil, LetterManifest{}, DraftManifest{}, err
		}
		for _, cp := range copied {
			if _, exists := seen[cp.name]; exists {
				continue
			}
			if err := addPart(cp.name, cp.summary, cp.data); err != nil {
				return nil, LetterManifest{}, DraftManifest{}, err
			}
		}
	}

	lm := LetterManifest{
		V:      LetterFormatVersion,
		Type:   dm.Type,
		Title:  dm.Title,
		Intent: dm.Intent,
		Parts:  make([]LetterPart, len(entries)),
	}
	for i, e := range entries {
		lm.Parts[i] = e.part
	}
	if err := ValidateManifest(lm); err != nil {
		return nil, LetterManifest{}, DraftManifest{}, err
	}

	manifestJSON, err := json.MarshalIndent(lm, "", "  ")
	if err != nil {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: marshaling manifest: %w", err)
	}
	if len(manifestJSON) > MaxManifestSize {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: packed manifest exceeds %d bytes", MaxManifestSize)
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := writeZipEntry(zw, "manifest.json", manifestJSON, zip.Deflate); err != nil {
		zw.Close()
		return nil, LetterManifest{}, DraftManifest{}, err
	}
	for _, e := range entries {
		method := zip.Deflate
		if e.part.Kind == "image" {
			method = zip.Store
		}
		if err := writeZipEntry(zw, e.part.Name, e.data, method); err != nil {
			zw.Close()
			return nil, LetterManifest{}, DraftManifest{}, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: closing letter zip: %w", err)
	}
	out := buf.Bytes()
	if len(out) > MaxMailSize {
		return nil, LetterManifest{}, DraftManifest{}, fmt.Errorf("mailbox: packed letter exceeds %d bytes", MaxMailSize)
	}
	return out, lm, dm, nil
}

func writeZipEntry(zw *zip.Writer, name string, data []byte, method uint16) error {
	hdr := &zip.FileHeader{
		Name:   name,
		Method: method,
	}
	hdr.SetMode(0o644)
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return fmt.Errorf("mailbox: creating zip entry %q: %w", name, err)
	}
	if _, err := w.Write(data); err != nil {
		return fmt.Errorf("mailbox: writing zip entry %q: %w", name, err)
	}
	return nil
}

func classifyPartBytes(name string, data []byte) (kind, mediaType string, err error) {
	if len(data) > 0 {
		sniffed := http.DetectContentType(data[:min(len(data), 512)])
		if slices.Contains(allowedImages, sniffed) {
			if len(data) > MaxImageSize {
				return "", "", fmt.Errorf("mailbox: image %q exceeds %d bytes", name, MaxImageSize)
			}
			return "image", sniffed, nil
		}
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", "", fmt.Errorf("mailbox: file %q is neither UTF-8 text nor a supported image", name)
	}
	ext := strings.ToLower(filepath.Ext(name))
	if ext == ".md" || ext == ".markdown" {
		return "text", "text/markdown", nil
	}
	return "text", "text/plain", nil
}

type entityFile struct {
	name    string
	summary string
	data    []byte
}

func loadEntityParts(biblioRoot string, ent DraftEntity) ([]entityFile, error) {
	if strings.ContainsAny(ent.Name, "/\\\x00") || ent.Name == "" || ent.Name == "." || ent.Name == ".." || strings.HasPrefix(ent.Name, ".") {
		return nil, fmt.Errorf("mailbox: invalid entity name %q", ent.Name)
	}
	switch ent.Kind {
	case "book":
		return loadBookEntity(biblioRoot, ent.Name)
	case "task":
		return loadTaskEntity(biblioRoot, ent.Name)
	case "law":
		return loadDocEntity(filepath.Join(biblioRoot, "laws"), lawsIndex, "laws", ent.Name)
	case "handover":
		return loadDocEntity(filepath.Join(biblioRoot, "handover"), handoverIndex, "handovers", ent.Name)
	default:
		return nil, fmt.Errorf("mailbox: unknown entity kind %q", ent.Kind)
	}
}

func bookIdentity(name string) string {
	if i := strings.IndexByte(name, '['); i >= 0 {
		return name[:i]
	}
	return name
}

func loadBookEntity(biblioRoot, requested string) ([]entityFile, error) {
	id := bookIdentity(requested)
	if id == "" {
		return nil, fmt.Errorf("mailbox: invalid book entity %q", requested)
	}
	booksDir := filepath.Join(biblioRoot, "books")
	entries, err := os.ReadDir(booksDir)
	if err != nil {
		return nil, fmt.Errorf("mailbox: reading books dir: %w", err)
	}
	match := ""
	for _, e := range entries {
		if e.Type()&os.ModeType == os.ModeDir && bookIdentity(e.Name()) == id {
			if match != "" {
				return nil, fmt.Errorf("mailbox: duplicate book identity %q", id)
			}
			match = e.Name()
		}
	}
	if match == "" {
		return nil, fmt.Errorf("mailbox: book %q not found", id)
	}
	dir := filepath.Join(booksDir, match)
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("mailbox: reading book %q: %w", id, err)
	}
	var out []entityFile
	for _, f := range files {
		if !f.Type().IsRegular() || !strings.HasSuffix(f.Name(), ".md") || strings.HasPrefix(f.Name(), ".") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			return nil, fmt.Errorf("mailbox: reading book chapter %q: %w", f.Name(), err)
		}
		out = append(out, entityFile{
			name:    "books/" + id + "/" + f.Name(),
			summary: entitySummary("Book "+id, f.Name(), data),
			data:    data,
		})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mailbox: book %q has no markdown chapters", id)
	}
	return out, nil
}

func loadDocEntity(dir, indexFile, prefix, requested string) ([]entityFile, error) {
	base := strings.TrimSuffix(requested, ".md")
	if base == "" || base+".md" == indexFile || strings.ContainsAny(base, "/\\\x00") {
		return nil, fmt.Errorf("mailbox: invalid %s entity %q", prefix, requested)
	}
	fileName := base + ".md"
	for _, candidateDir := range []string{dir, filepath.Join(dir, "archive")} {
		entries, err := os.ReadDir(candidateDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Name() == fileName && e.Type().IsRegular() {
				data, err := os.ReadFile(filepath.Join(candidateDir, fileName))
				if err != nil {
					return nil, fmt.Errorf("mailbox: reading %s/%s: %w", prefix, fileName, err)
				}
				return []entityFile{{
					name:    prefix + "/" + fileName,
					summary: entitySummary(prefix, fileName, data),
					data:    data,
				}}, nil
			}
		}
	}
	return nil, fmt.Errorf("mailbox: %s entity %q not found", prefix, requested)
}

func loadTaskEntity(biblioRoot, slug string) ([]entityFile, error) {
	if slug == "archive" {
		return nil, errors.New("mailbox: invalid task slug archive")
	}
	scratchDir := filepath.Join(biblioRoot, "scratchpad")
	taskDir := ""
	for _, base := range []string{scratchDir, filepath.Join(scratchDir, "archive")} {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.Name() == slug && e.Type()&os.ModeType == os.ModeDir {
				taskDir = filepath.Join(base, slug)
				break
			}
		}
		if taskDir != "" {
			break
		}
	}
	if taskDir == "" {
		return nil, fmt.Errorf("mailbox: task %q not found", slug)
	}
	var out []entityFile
	var walk func(dir, rel string, depth int) error
	walk = func(dir, rel string, depth int) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return fmt.Errorf("mailbox: reading task %q: %w", slug, err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			childRel := e.Name()
			if rel != "" {
				childRel = rel + "/" + e.Name()
			}
			full := filepath.Join(dir, e.Name())
			switch {
			case e.Type().IsRegular():
				if len(out) >= maxEntityFiles {
					return nil
				}
				data, err := os.ReadFile(full)
				if err != nil {
					return fmt.Errorf("mailbox: reading task file %q: %w", childRel, err)
				}
				if _, _, err := classifyPartBytes(childRel, data); err != nil {
					// Skip unsupported binaries inside a task folder.
					continue
				}
				out = append(out, entityFile{
					name:    "tasks/" + slug + "/" + childRel,
					summary: entitySummary("Task "+slug, childRel, data),
					data:    data,
				})
			case e.Type()&os.ModeType == os.ModeDir && depth < maxTaskDepth:
				if err := walk(full, childRel, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(taskDir, "", 0); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("mailbox: task %q has no packable files", slug)
	}
	return out, nil
}

func entitySummary(label, name string, data []byte) string {
	s := label + ": " + name
	if utf8.Valid(data) && bytes.IndexByte(data, 0) < 0 {
		for line := range strings.SplitSeq(string(data), "\n") {
			trimmed := strings.TrimSpace(strings.TrimRight(line, "\r"))
			if strings.HasPrefix(trimmed, "#") {
				heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
				if heading != "" {
					s = heading
					break
				}
			}
		}
	}
	return truncateUTF8(s, MaxSummaryBytes)
}

// ensureRealSubpath confirms target sits inside root and neither target nor any ancestor
// between root and target is a symlink.
func ensureRealSubpath(root, target string) error {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("mailbox: resolving root: %w", err)
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("mailbox: resolving target: %w", err)
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("mailbox: path %q is outside project", target)
	}
	if rel == "." {
		info, err := os.Lstat(absTarget)
		if err != nil {
			return fmt.Errorf("mailbox: stating %q: %w", target, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("mailbox: %q must be a real directory", target)
		}
		return nil
	}
	cur := absRoot
	for seg := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			return fmt.Errorf("mailbox: stating %q: %w", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("mailbox: symlink refused at %q", cur)
		}
		if !info.IsDir() {
			return fmt.Errorf("mailbox: %q is not a directory", cur)
		}
	}
	return nil
}

// ensureRegularNoSymlink walks a slash-separated relative path under baseDir via Lstat
// at every segment and verifies the leaf is a regular file with no symlinks along the way.
func ensureRegularNoSymlink(baseDir, slashRel string) error {
	cur := baseDir
	segs := strings.Split(slashRel, "/")
	for i, seg := range segs {
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink refused at %q", slashRel)
		}
		if i < len(segs)-1 {
			if !info.IsDir() {
				return fmt.Errorf("%q is not a directory", seg)
			}
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("%q is not a regular file", slashRel)
		}
	}
	return nil
}

// CutText slices UTF-8 text at ReadCap bytes on a newline or rune boundary, matching standard.md 4.2.
func CutText(data []byte, offset int) (string, error) {
	if offset < 0 || offset > len(data) || (len(data) > 0 && offset == len(data)) {
		return "", ErrBadOffset
	}
	end := offset + ReadCap
	if end >= len(data) {
		return string(data[offset:]), nil
	}
	if nl := strings.LastIndexByte(string(data[offset:end]), '\n'); nl > 0 {
		end = offset + nl + 1
	} else {
		for end > offset && data[end]&0xC0 == 0x80 {
			end--
		}
	}
	return string(data[offset:end]) + fmt.Sprintf("\n[cut: %d of %d bytes shown, read again with offset %d]", end, len(data), end), nil
}
