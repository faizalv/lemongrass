// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/privfs"
	"github.com/faizalv/lemongrass/internal/project"
)

const (
	DefaultReplyRateLimit  = 20
	DefaultReplyRateWindow = time.Hour
	DefaultReplyQuotaBytes = 2 << 20 // 2 MiB per local reader token
	DefaultManyAddrLimit   = 4
	DefaultManyAddrWindow  = 24 * time.Hour
)

var (
	ErrInvalidParams  = errors.New("mailbox: invalid parameters")
	ErrLetterNotFound = errors.New("mailbox: letter not found; call read with no path to list your inbox")
	ErrPartNotFound   = errors.New("mailbox: part not found")
	ErrPayloadCorrupt = errors.New("mailbox: letter payload could not be read")
	ErrBadOffset      = errors.New("mailbox: offset is past the end of the part")
	ErrOffsetTextOnly = errors.New("mailbox: offset applies only when reading a text part")
	ErrOffsetImage    = errors.New("mailbox: offset is not supported for images")
	ErrPostcodeDenied = errors.New("mailbox: you may not write to that postcode; call postcodes for where you may write")
	ErrReplyTooLarge  = errors.New("mailbox: message exceeds 48 KiB limit")
	ErrReplyRateLimit = errors.New("mailbox: reply rate limit exceeded; try again later")
	ErrReplyQuota     = errors.New("mailbox: reply storage quota exceeded")
)

// ToolError marks an error that must be returned to the MCP client with isError: true.
type ToolError struct {
	Msg string
}

func (e ToolError) Error() string { return e.Msg }

// ReadResult is returned by PostOffice.Read: either plain text or an image payload.
type ReadResult struct {
	Text  string
	Image []byte
	MIME  string
}

// LocalPostcode binds a registered project to an 8-character postcode on the local post office.
type LocalPostcode struct {
	ProjectID string    `json:"projectId"`
	Alias     string    `json:"alias"`
	Postcode  string    `json:"postcode"`
	CreatedAt time.Time `json:"createdAt"`
}

// AddressNotice warns that a reader token was used from unusually many client addresses.
type AddressNotice struct {
	GrantID      string    `json:"grantId"`
	Kind         string    `json:"kind"`
	AddressCount int       `json:"addressCount"`
	RaisedAt     time.Time `json:"raisedAt"`
	Dismissed    bool      `json:"dismissed"`
}

// ReaderStats summarizes local post office usage for one grant.
type ReaderStats struct {
	HeldCount  int   `json:"heldCount"`
	ReplyBytes int64 `json:"replyBytes"`
}

type heldLetter struct {
	MailID       string               `json:"mail_id"`
	GrantID      string               `json:"grant_id"`
	ProjectID    string               `json:"project_id"`
	FromPostcode string               `json:"from_postcode"`
	FromLabel    string               `json:"from_label"`
	InReplyTo    string               `json:"in_reply_to,omitempty"`
	SentAt       time.Time            `json:"sent_at"`
	Manifest     LetterManifest       `json:"manifest"`
	DeliveredAt  *time.Time           `json:"delivered_at,omitempty"`
	MarkedParts  map[string]time.Time `json:"marked_parts,omitempty"`
	ReadAt       *time.Time           `json:"read_at,omitempty"`
	Released     bool                 `json:"released"`
}

type permittedPostcode struct {
	Postcode  string    `json:"postcode"`
	ProjectID string    `json:"project_id"`
	Label     string    `json:"label"`
	GrantedAt time.Time `json:"granted_at"`
}

type replyLedger struct {
	Timestamps []time.Time `json:"timestamps,omitempty"`
	TotalBytes int64       `json:"total_bytes"`
}

type persistedState struct {
	V           int                             `json:"v"`
	Postcodes   map[string]LocalPostcode        `json:"postcodes"`
	Letters     []heldLetter                    `json:"letters"`
	Permitted   map[string][]permittedPostcode  `json:"permitted"`
	Replies     map[string]replyLedger          `json:"replies"`
	Unread      map[string][]string             `json:"unread"`
	TokenHashes map[string]string               `json:"token_hashes"`
	ClientAddrs map[string]map[string]time.Time `json:"client_addrs"`
	Notices     map[string]AddressNotice        `json:"notices"`
}

// PostOffice implements the daemon-owned local post office (mailbox-state.json + mailbox-blobs/).
type PostOffice struct {
	statePath string
	blobsDir  string
	projects  func() ([]project.Project, error)
	now       func() time.Time

	ReplyRateLimit  int
	ReplyRateWindow time.Duration
	ReplyQuotaBytes int64
	ManyAddrLimit   int
	ManyAddrWindow  time.Duration

	OnReply       func(projectID, mailID string)
	OnManyAddress func(grantID string, count int)

	mu    sync.Mutex
	state persistedState
}

func NewPostOffice(statePath, blobsDir string, projectsFn func() ([]project.Project, error)) (*PostOffice, error) {
	if projectsFn == nil {
		projectsFn = project.List
	}
	po := &PostOffice{
		statePath:       statePath,
		blobsDir:        blobsDir,
		projects:        projectsFn,
		now:             time.Now,
		ReplyRateLimit:  DefaultReplyRateLimit,
		ReplyRateWindow: DefaultReplyRateWindow,
		ReplyQuotaBytes: DefaultReplyQuotaBytes,
		ManyAddrLimit:   DefaultManyAddrLimit,
		ManyAddrWindow:  DefaultManyAddrWindow,
	}
	if err := po.load(); err != nil {
		return nil, err
	}
	return po, nil
}

func (po *PostOffice) SetClock(fn func() time.Time) {
	po.mu.Lock()
	po.now = fn
	po.mu.Unlock()
}

func emptyState() persistedState {
	return persistedState{
		V:           1,
		Postcodes:   map[string]LocalPostcode{},
		Letters:     []heldLetter{},
		Permitted:   map[string][]permittedPostcode{},
		Replies:     map[string]replyLedger{},
		Unread:      map[string][]string{},
		TokenHashes: map[string]string{},
		ClientAddrs: map[string]map[string]time.Time{},
		Notices:     map[string]AddressNotice{},
	}
}

func (po *PostOffice) load() error {
	po.mu.Lock()
	defer po.mu.Unlock()
	raw, err := os.ReadFile(po.statePath)
	if os.IsNotExist(err) {
		po.state = emptyState()
		return nil
	}
	if err != nil {
		return fmt.Errorf("mailbox: reading %s: %w", po.statePath, err)
	}
	st := emptyState()
	if err := json.Unmarshal(raw, &st); err != nil {
		return fmt.Errorf("mailbox: parsing %s: %w", po.statePath, err)
	}
	if st.Postcodes == nil {
		st.Postcodes = map[string]LocalPostcode{}
	}
	if st.Permitted == nil {
		st.Permitted = map[string][]permittedPostcode{}
	}
	if st.Replies == nil {
		st.Replies = map[string]replyLedger{}
	}
	if st.Unread == nil {
		st.Unread = map[string][]string{}
	}
	if st.TokenHashes == nil {
		st.TokenHashes = map[string]string{}
	}
	if st.ClientAddrs == nil {
		st.ClientAddrs = map[string]map[string]time.Time{}
	}
	if st.Notices == nil {
		st.Notices = map[string]AddressNotice{}
	}
	po.state = st
	return nil
}

func (po *PostOffice) saveLocked() error {
	if err := privfs.MkdirAll(filepath.Dir(po.statePath)); err != nil {
		return fmt.Errorf("mailbox: creating state dir: %w", err)
	}
	po.state.V = 1
	data, err := json.MarshalIndent(po.state, "", "  ")
	if err != nil {
		return fmt.Errorf("mailbox: marshaling state: %w", err)
	}
	if err := atomicfile.Write(po.statePath, data, 0o600); err != nil {
		return fmt.Errorf("mailbox: writing %s: %w", po.statePath, err)
	}
	return nil
}

// ReconcileConfig reacts to grant rotations (clearing many-addresses notices when tokenHash changes),
// grant revocations (releasing held blobs while keeping sent status), and project postcode overrides.
func (po *PostOffice) ReconcileConfig(cfg Config) error {
	po.mu.Lock()
	defer po.mu.Unlock()

	dirty := false
	for _, pa := range cfg.Projects {
		if pa.ProjectID == "" {
			continue
		}
		cur, exists := po.state.Postcodes[pa.ProjectID]
		if ValidPostcode(pa.Postcode) && (!exists || cur.Postcode != pa.Postcode || (pa.Alias != "" && cur.Alias != pa.Alias)) {
			alias := pa.Alias
			if alias == "" {
				alias = cur.Alias
			}
			created := cur.CreatedAt
			if created.IsZero() {
				created = po.now().UTC()
			}
			po.state.Postcodes[pa.ProjectID] = LocalPostcode{
				ProjectID: pa.ProjectID,
				Alias:     alias,
				Postcode:  pa.Postcode,
				CreatedAt: created,
			}
			dirty = true
		}
	}

	activeGrants := make(map[string]Grant, len(cfg.Grants))
	for _, g := range cfg.Grants {
		activeGrants[g.ID] = g
		prevHash, seen := po.state.TokenHashes[g.ID]
		if !seen || prevHash != g.TokenHash {
			po.state.TokenHashes[g.ID] = g.TokenHash
			if seen && prevHash != g.TokenHash {
				// Token rotated: keep held letters/marks/postcodes, clear old IP tracking and notice.
				delete(po.state.ClientAddrs, g.ID)
				delete(po.state.Notices, g.ID)
			}
			dirty = true
		}
		if g.Revoked {
			if po.releaseGrantBlobsLocked(g.ID) {
				dirty = true
			}
		}
	}

	// Also clean up blobs for grants removed from mailbox.json.
	for i := range po.state.Letters {
		l := &po.state.Letters[i]
		if !l.Released {
			if _, ok := activeGrants[l.GrantID]; !ok {
				l.Released = true
				_ = os.Remove(po.blobPath(l.MailID))
				dirty = true
			}
		}
	}

	if dirty {
		return po.saveLocked()
	}
	return nil
}

func (po *PostOffice) releaseGrantBlobsLocked(grantID string) bool {
	changed := false
	for i := range po.state.Letters {
		l := &po.state.Letters[i]
		if l.GrantID == grantID && !l.Released {
			l.Released = true
			_ = os.Remove(po.blobPath(l.MailID))
			changed = true
		}
	}
	return changed
}

func (po *PostOffice) blobPath(mailID string) string {
	return filepath.Join(po.blobsDir, mailID+".zip")
}

// EnsurePostcode returns a stable 8-character postcode for projectID, preferring mailbox.json's
// configured postcode (e.g. from Link) and otherwise generating and persisting a local postcode.
func (po *PostOffice) EnsurePostcode(cfg Config, proj project.Project) (LocalPostcode, error) {
	po.mu.Lock()
	defer po.mu.Unlock()
	lp, dirty := po.ensurePostcodeLocked(cfg, proj)
	if dirty {
		if err := po.saveLocked(); err != nil {
			return LocalPostcode{}, err
		}
	}
	return lp, nil
}

func (po *PostOffice) ensurePostcodeLocked(cfg Config, proj project.Project) (LocalPostcode, bool) {
	alias := defaultAlias(proj.Name)
	cfgPostcode := ""
	for _, pa := range cfg.Projects {
		if pa.ProjectID == proj.ID {
			if pa.Alias != "" {
				alias = pa.Alias
			}
			if ValidPostcode(pa.Postcode) {
				cfgPostcode = pa.Postcode
			}
			break
		}
	}
	if cur, ok := po.state.Postcodes[proj.ID]; ok {
		dirty := false
		if cfgPostcode != "" && cur.Postcode != cfgPostcode {
			cur.Postcode = cfgPostcode
			dirty = true
		}
		if alias != "" && cur.Alias != alias {
			cur.Alias = alias
			dirty = true
		}
		if dirty {
			po.state.Postcodes[proj.ID] = cur
		}
		return cur, dirty
	}
	pc := cfgPostcode
	if pc == "" {
		pc = po.uniquePostcodeLocked()
	}
	lp := LocalPostcode{
		ProjectID: proj.ID,
		Alias:     alias,
		Postcode:  pc,
		CreatedAt: po.now().UTC(),
	}
	po.state.Postcodes[proj.ID] = lp
	return lp, true
}

func (po *PostOffice) uniquePostcodeLocked() string {
	used := make(map[string]struct{}, len(po.state.Postcodes))
	for _, lp := range po.state.Postcodes {
		used[lp.Postcode] = struct{}{}
	}
	for {
		pc := NewPostcode()
		if _, dup := used[pc]; !dup {
			return pc
		}
	}
}

func defaultAlias(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '.' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "project"
	}
	return s
}

// QueueLetter packs and stores a letter for a local reader grant, persists the blob and sent record,
// and permits the reader to reply to the sending project's postcode.
func (po *PostOffice) QueueLetter(cfg Config, proj project.Project, draftID string, grant Grant) (SentRecord, error) {
	if grant.Revoked || !po.now().Before(grant.ExpiresAt) {
		return SentRecord{}, errors.New("mailbox: reader grant is revoked or expired")
	}
	draftDir := filepath.Join(proj.Path, biblioDir, "mailbox", "out", draftID)
	zipBytes, manifest, draft, err := PackDraft(proj.Path, draftDir)
	if err != nil {
		return SentRecord{}, err
	}
	return po.QueuePacked(cfg, proj, draftID, draft.InReplyTo, grant, zipBytes, manifest)
}

// QueuePacked queues already-packed standard v1 ZIP bytes for a local reader grant.
func (po *PostOffice) QueuePacked(cfg Config, proj project.Project, draftID, inReplyTo string, grant Grant, zipBytes []byte, manifest LetterManifest) (SentRecord, error) {
	if grant.Revoked || !po.now().Before(grant.ExpiresAt) {
		return SentRecord{}, errors.New("mailbox: reader grant is revoked or expired")
	}
	if _, err := ParseLetter(zipBytes); err != nil {
		return SentRecord{}, err
	}
	mailID := NewMailID()
	now := po.now().UTC()

	po.mu.Lock()
	lp, _ := po.ensurePostcodeLocked(cfg, proj)
	if err := privfs.MkdirAll(po.blobsDir); err != nil {
		po.mu.Unlock()
		return SentRecord{}, fmt.Errorf("mailbox: creating blobs dir: %w", err)
	}
	if err := atomicfile.Write(po.blobPath(mailID), zipBytes, 0o600); err != nil {
		po.mu.Unlock()
		return SentRecord{}, fmt.Errorf("mailbox: writing letter blob: %w", err)
	}
	po.state.Letters = append(po.state.Letters, heldLetter{
		MailID:       mailID,
		GrantID:      grant.ID,
		ProjectID:    proj.ID,
		FromPostcode: lp.Postcode,
		FromLabel:    lp.Alias,
		InReplyTo:    inReplyTo,
		SentAt:       now,
		Manifest:     manifest,
		MarkedParts:  map[string]time.Time{},
	})
	po.grantPostcodeLocked(grant.ID, lp)
	if err := po.saveLocked(); err != nil {
		po.mu.Unlock()
		return SentRecord{}, err
	}
	po.mu.Unlock()

	rec := SentRecord{
		V:            LetterFormatVersion,
		MailID:       mailID,
		Transport:    "ngrok",
		FromPostcode: lp.Postcode,
		ToType:       "reader",
		ToID:         grant.ID,
		ToLabel:      grant.Label,
		ToGrant:      grant.ID,
		InReplyTo:    inReplyTo,
		SentAt:       now,
		DraftID:      draftID,
		Manifest:     manifest,
	}
	if err := WriteSentRecord(proj.Path, rec); err != nil {
		return SentRecord{}, err
	}
	return rec, nil
}

func (po *PostOffice) grantPostcodeLocked(grantID string, lp LocalPostcode) {
	list := po.state.Permitted[grantID]
	for i := range list {
		if list[i].ProjectID == lp.ProjectID || list[i].Postcode == lp.Postcode {
			list[i].Postcode = lp.Postcode
			list[i].Label = lp.Alias
			po.state.Permitted[grantID] = list
			return
		}
	}
	po.state.Permitted[grantID] = append(list, permittedPostcode{
		Postcode:  lp.Postcode,
		ProjectID: lp.ProjectID,
		Label:     lp.Alias,
		GrantedAt: po.now().UTC(),
	})
}

// Postcodes implements the MCP `postcodes` tool (standard.md Section 4.1).
func (po *PostOffice) Postcodes(cfg Config, grant Grant) (string, error) {
	projects, err := po.projects()
	if err != nil {
		return "", fmt.Errorf("mailbox: listing projects: %w", err)
	}
	liveProjects := make(map[string]project.Project, len(projects))
	for _, p := range projects {
		liveProjects[p.ID] = p
	}

	po.mu.Lock()
	defer po.mu.Unlock()
	list := po.state.Permitted[grant.ID]
	var lines []string
	for _, perm := range list {
		proj, ok := liveProjects[perm.ProjectID]
		if !ok {
			continue
		}
		lp, _ := po.ensurePostcodeLocked(cfg, proj)
		lines = append(lines, lp.Postcode+" "+lp.Alias)
	}
	if len(lines) == 0 {
		return "No postcodes available yet.", nil
	}
	return strings.Join(lines, "\n"), nil
}

// Read implements the MCP `read` tool (standard.md Section 4.2).
func (po *PostOffice) Read(cfg Config, grant Grant, path string, offset int) (ReadResult, error) {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		if offset != 0 {
			return ReadResult{}, ToolError{Msg: ErrOffsetTextOnly.Error()}
		}
		return po.readInbox(cfg, grant)
	}
	mailID, partName, hasPart := strings.Cut(trimmed, "/")
	if !ValidMailID(mailID) {
		return ReadResult{}, ToolError{Msg: ErrLetterNotFound.Error()}
	}
	if !hasPart {
		if offset != 0 {
			return ReadResult{}, ToolError{Msg: ErrOffsetTextOnly.Error()}
		}
		return po.readReceipt(cfg, grant, mailID)
	}
	return po.readPart(grant, mailID, partName, offset)
}

func (po *PostOffice) readInbox(cfg Config, grant Grant) (ReadResult, error) {
	projects, _ := po.projects()
	liveProjects := make(map[string]project.Project, len(projects))
	for _, p := range projects {
		liveProjects[p.ID] = p
	}

	po.mu.Lock()
	defer po.mu.Unlock()
	var lines []string
	for _, l := range po.state.Letters {
		if l.GrantID != grant.ID || l.Released {
			continue
		}
		label := po.senderLabelLocked(cfg, liveProjects, l)
		line := fmt.Sprintf("%s | from %s (%s) | %s | %s (%d/%d parts read)",
			l.MailID,
			l.FromPostcode,
			label,
			l.SentAt.UTC().Format("2006-01-02 15:04 UTC"),
			l.Manifest.Title,
			len(l.MarkedParts),
			len(l.Manifest.Parts),
		)
		if l.InReplyTo != "" {
			line += " | reply to " + l.InReplyTo
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ReadResult{Text: "No unread mail."}, nil
	}
	return ReadResult{Text: strings.Join(lines, "\n")}, nil
}

func (po *PostOffice) senderLabelLocked(cfg Config, liveProjects map[string]project.Project, l heldLetter) string {
	if proj, ok := liveProjects[l.ProjectID]; ok {
		lp, _ := po.ensurePostcodeLocked(cfg, proj)
		if lp.Alias != "" {
			return lp.Alias
		}
	}
	return "removed postcode"
}

func (po *PostOffice) readReceipt(cfg Config, grant Grant, mailID string) (ReadResult, error) {
	projects, _ := po.projects()
	liveProjects := make(map[string]project.Project, len(projects))
	for _, p := range projects {
		liveProjects[p.ID] = p
	}

	po.mu.Lock()
	defer po.mu.Unlock()
	idx := po.findHeldLocked(grant.ID, mailID)
	if idx < 0 {
		return ReadResult{}, ToolError{Msg: ErrLetterNotFound.Error()}
	}
	l := &po.state.Letters[idx]
	if l.DeliveredAt == nil {
		now := po.now().UTC()
		l.DeliveredAt = &now
		if err := po.saveLocked(); err != nil {
			return ReadResult{}, err
		}
	}
	label := po.senderLabelLocked(cfg, liveProjects, *l)
	var b strings.Builder
	fmt.Fprintf(&b, "mail: %s\n", l.MailID)
	fmt.Fprintf(&b, "from: %s (%s)\n", l.FromPostcode, label)
	fmt.Fprintf(&b, "sent: %s\n", l.SentAt.UTC().Format("2006-01-02 15:04 UTC"))
	if l.InReplyTo != "" {
		fmt.Fprintf(&b, "reply_to: %s\n", l.InReplyTo)
	}
	if l.Manifest.Type != "" {
		fmt.Fprintf(&b, "type: %s\n", l.Manifest.Type)
	}
	fmt.Fprintf(&b, "title: %s\n", l.Manifest.Title)
	if l.Manifest.Intent != "" {
		fmt.Fprintf(&b, "intent: %s\n", l.Manifest.Intent)
	}
	b.WriteString("\nparts:\n")
	for _, p := range l.Manifest.Parts {
		meta := fmt.Sprintf("%d B, %s", p.Size, p.Kind)
		if _, marked := l.MarkedParts[p.Name]; marked {
			meta += ", read"
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", p.Name, meta, p.Summary)
	}
	fmt.Fprintf(&b, "\nRead a part with path %q. Call mark as you finish parts, and mark with all: true to release.", l.MailID+"/<part>")
	return ReadResult{Text: b.String()}, nil
}

func (po *PostOffice) readPart(grant Grant, mailID, partName string, offset int) (ReadResult, error) {
	po.mu.Lock()
	idx := po.findHeldLocked(grant.ID, mailID)
	if idx < 0 {
		po.mu.Unlock()
		return ReadResult{}, ToolError{Msg: ErrLetterNotFound.Error()}
	}
	l := &po.state.Letters[idx]
	var target *LetterPart
	for i := range l.Manifest.Parts {
		if l.Manifest.Parts[i].Name == partName {
			p := l.Manifest.Parts[i]
			target = &p
			break
		}
	}
	if target == nil {
		po.mu.Unlock()
		return ReadResult{}, ToolError{Msg: fmt.Sprintf("mailbox: part not found; call read(%q) to list its parts", mailID)}
	}
	if l.DeliveredAt == nil {
		now := po.now().UTC()
		l.DeliveredAt = &now
		if err := po.saveLocked(); err != nil {
			po.mu.Unlock()
			return ReadResult{}, err
		}
	}
	blobFile := po.blobPath(mailID)
	po.mu.Unlock()

	raw, err := os.ReadFile(blobFile)
	if err != nil {
		return ReadResult{}, ToolError{Msg: ErrPayloadCorrupt.Error()}
	}
	parsed, err := ParseLetter(raw)
	if err != nil {
		return ReadResult{}, ToolError{Msg: ErrPayloadCorrupt.Error()}
	}
	data, ok := parsed.Data[partName]
	if !ok {
		return ReadResult{}, ToolError{Msg: ErrPayloadCorrupt.Error()}
	}
	if target.Kind == "image" {
		if offset != 0 {
			return ReadResult{}, ToolError{Msg: ErrOffsetImage.Error()}
		}
		return ReadResult{Image: data, MIME: target.MediaType}, nil
	}
	text, err := CutText(data, offset)
	if err != nil {
		return ReadResult{}, ToolError{Msg: ErrBadOffset.Error()}
	}
	return ReadResult{Text: text}, nil
}

// Mark implements the MCP `mark` tool (standard.md Section 4.3).
func (po *PostOffice) Mark(grant Grant, mailID string, parts []string, all bool) (string, error) {
	if !ValidMailID(mailID) {
		return "", fmt.Errorf("%w: invalid mail_id", ErrInvalidParams)
	}
	if !all && len(parts) == 0 {
		return "", fmt.Errorf("%w: supply non-empty parts or all: true", ErrInvalidParams)
	}

	po.mu.Lock()
	defer po.mu.Unlock()
	idx := po.findHeldLocked(grant.ID, mailID)
	if idx < 0 {
		return "", ToolError{Msg: ErrLetterNotFound.Error()}
	}
	l := &po.state.Letters[idx]
	known := make(map[string]struct{}, len(l.Manifest.Parts))
	for _, p := range l.Manifest.Parts {
		known[p.Name] = struct{}{}
	}
	for _, name := range parts {
		if _, ok := known[name]; !ok {
			return "", ToolError{Msg: fmt.Sprintf("mailbox: unknown part %q; call read(%q) to list its parts", name, mailID)}
		}
	}
	now := po.now().UTC()
	if l.DeliveredAt == nil {
		t := now
		l.DeliveredAt = &t
	}
	if l.MarkedParts == nil {
		l.MarkedParts = map[string]time.Time{}
	}
	newlyMarked := 0
	for _, name := range parts {
		if _, exists := l.MarkedParts[name]; !exists {
			l.MarkedParts[name] = now
			newlyMarked++
		}
	}
	if all {
		t := now
		l.ReadAt = &t
		l.Released = true
		_ = os.Remove(po.blobPath(l.MailID))
		if err := po.saveLocked(); err != nil {
			return "", err
		}
		return fmt.Sprintf("Marked %s done and released.", mailID), nil
	}
	if err := po.saveLocked(); err != nil {
		return "", err
	}
	return fmt.Sprintf("Marked %d part(s) read on %s (%d/%d read). Letter stays in inbox until marked with all: true.",
		newlyMarked, mailID, len(l.MarkedParts), len(l.Manifest.Parts)), nil
}

// Write implements the MCP `write` tool with reply filters (standard.md Section 4.4).
func (po *PostOffice) Write(cfg Config, grant Grant, postcode, text, inReplyTo string) (string, error) {
	postcode = strings.TrimSpace(postcode)
	if postcode == "" || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%w: postcode and non-empty text are required", ErrInvalidParams)
	}
	if inReplyTo != "" && !ValidMailID(inReplyTo) {
		return "", fmt.Errorf("%w: invalid in_reply_to", ErrInvalidParams)
	}
	if !utf8.ValidString(text) || bytes.IndexByte([]byte(text), 0) >= 0 {
		return "", ToolError{Msg: "mailbox: reply must be valid UTF-8 text without NUL bytes"}
	}
	if len(text) > MaxReplyBytes {
		return "", ToolError{Msg: ErrReplyTooLarge.Error()}
	}

	projects, err := po.projects()
	if err != nil {
		return "", fmt.Errorf("mailbox: listing projects: %w", err)
	}
	liveProjects := make(map[string]project.Project, len(projects))
	for _, p := range projects {
		liveProjects[p.ID] = p
	}

	po.mu.Lock()
	var targetProject project.Project
	var targetPostcode LocalPostcode
	allowed := false
	for _, perm := range po.state.Permitted[grant.ID] {
		proj, ok := liveProjects[perm.ProjectID]
		if !ok {
			continue
		}
		lp, _ := po.ensurePostcodeLocked(cfg, proj)
		if lp.Postcode == postcode {
			targetProject = proj
			targetPostcode = lp
			allowed = true
			break
		}
	}
	if !allowed {
		po.mu.Unlock()
		return "", ToolError{Msg: ErrPostcodeDenied.Error()}
	}

	now := po.now().UTC()
	ledger := po.state.Replies[grant.ID]
	cutoff := now.Add(-po.ReplyRateWindow)
	recent := make([]time.Time, 0, len(ledger.Timestamps))
	for _, ts := range ledger.Timestamps {
		if ts.After(cutoff) {
			recent = append(recent, ts)
		}
	}
	if len(recent) >= po.ReplyRateLimit {
		po.mu.Unlock()
		return "", ToolError{Msg: ErrReplyRateLimit.Error()}
	}
	if ledger.TotalBytes+int64(len(text)) > po.ReplyQuotaBytes {
		po.mu.Unlock()
		return "", ToolError{Msg: ErrReplyQuota.Error()}
	}

	mailID := NewMailID()
	env := Envelope{
		V:          LetterFormatVersion,
		MailID:     mailID,
		Transport:  "ngrok",
		Kind:       "question",
		From:       grant.ID,
		FromLabel:  grant.Label,
		ToPostcode: targetPostcode.Postcode,
		FromGrant:  grant.ID,
		InReplyTo:  inReplyTo,
		SentAt:     now,
	}
	title := "Reply from " + grant.Label
	if grant.Label == "" {
		title = "Reply from reader"
	}
	if _, err := WriteReplyToDir(targetProject.Path, mailID, title, text, env); err != nil {
		po.mu.Unlock()
		return "", err
	}

	ledger.Timestamps = append(recent, now)
	ledger.TotalBytes += int64(len(text))
	po.state.Replies[grant.ID] = ledger
	po.state.Unread[targetProject.ID] = append(po.state.Unread[targetProject.ID], mailID)
	if err := po.saveLocked(); err != nil {
		po.mu.Unlock()
		return "", err
	}
	cb := po.OnReply
	po.mu.Unlock()

	if cb != nil {
		cb(targetProject.ID, mailID)
	}
	return fmt.Sprintf("Sent to postcode %s (mail id: %s).", targetPostcode.Postcode, mailID), nil
}

// RecordClientAddr tracks distinct non-loopback client addresses per grant and raises a
// many_addresses notice when the threshold is reached within the configured window.
func (po *PostOffice) RecordClientAddr(grantID, addr string) {
	ip := normalizeClientIP(addr)
	if ip == "" {
		return
	}
	po.mu.Lock()
	now := po.now().UTC()
	cutoff := now.Add(-po.ManyAddrWindow)
	seen := po.state.ClientAddrs[grantID]
	if seen == nil {
		seen = map[string]time.Time{}
	}
	for k, ts := range seen {
		if ts.Before(cutoff) {
			delete(seen, k)
		}
	}
	seen[ip] = now
	po.state.ClientAddrs[grantID] = seen
	count := len(seen)

	notify := false
	if count >= po.ManyAddrLimit {
		prev, existed := po.state.Notices[grantID]
		if !existed || prev.AddressCount < count {
			po.state.Notices[grantID] = AddressNotice{
				GrantID:      grantID,
				Kind:         "many_addresses",
				AddressCount: count,
				RaisedAt:     now,
				Dismissed:    false,
			}
			notify = true
		}
	}
	_ = po.saveLocked()
	cb := po.OnManyAddress
	po.mu.Unlock()

	if notify && cb != nil {
		cb(grantID, count)
	}
}

func normalizeClientIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	ip := net.ParseIP(s)
	if ip == nil || ip.IsLoopback() || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}

// DismissNotice marks a grant's many_addresses notice dismissed.
func (po *PostOffice) DismissNotice(grantID string) error {
	po.mu.Lock()
	defer po.mu.Unlock()
	n, ok := po.state.Notices[grantID]
	if !ok {
		return nil
	}
	n.Dismissed = true
	po.state.Notices[grantID] = n
	return po.saveLocked()
}

// MarkLocalRead clears the unread flag for a local reply mail id.
func (po *PostOffice) MarkLocalRead(projectID, mailID string) error {
	po.mu.Lock()
	defer po.mu.Unlock()
	ids := po.state.Unread[projectID]
	filtered := make([]string, 0, len(ids))
	changed := false
	for _, id := range ids {
		if id == mailID {
			changed = true
			continue
		}
		filtered = append(filtered, id)
	}
	if !changed {
		return nil
	}
	if len(filtered) == 0 {
		delete(po.state.Unread, projectID)
	} else {
		po.state.Unread[projectID] = filtered
	}
	return po.saveLocked()
}

// IsLocalUnread reports whether (projectID, mailID) is an unread local post office reply.
func (po *PostOffice) IsLocalUnread(projectID, mailID string) bool {
	po.mu.Lock()
	defer po.mu.Unlock()
	return slices.Contains(po.state.Unread[projectID], mailID)
}

// UnreadSummary returns total and per-project unread counts for local post office replies.
func (po *PostOffice) UnreadSummary() (int, map[string]int) {
	po.mu.Lock()
	defer po.mu.Unlock()
	byProj := make(map[string]int, len(po.state.Unread))
	total := 0
	for pid, ids := range po.state.Unread {
		if len(ids) > 0 {
			byProj[pid] = len(ids)
			total += len(ids)
		}
	}
	return total, byProj
}

// Notices returns all undismissed notices sorted by RaisedAt.
func (po *PostOffice) Notices() []AddressNotice {
	po.mu.Lock()
	defer po.mu.Unlock()
	out := make([]AddressNotice, 0, len(po.state.Notices))
	for _, n := range po.state.Notices {
		if !n.Dismissed {
			out = append(out, n)
		}
	}
	slices.SortFunc(out, func(a, b AddressNotice) int {
		if a.RaisedAt.Before(b.RaisedAt) {
			return -1
		}
		if b.RaisedAt.Before(a.RaisedAt) {
			return 1
		}
		return strings.Compare(a.GrantID, b.GrantID)
	})
	return out
}

// ReaderStatsMap returns held letter counts and reply storage usage per grant.
func (po *PostOffice) ReaderStatsMap() map[string]ReaderStats {
	po.mu.Lock()
	defer po.mu.Unlock()
	out := map[string]ReaderStats{}
	for _, l := range po.state.Letters {
		if !l.Released {
			st := out[l.GrantID]
			st.HeldCount++
			out[l.GrantID] = st
		}
	}
	for gid, rep := range po.state.Replies {
		st := out[gid]
		st.ReplyBytes = rep.TotalBytes
		out[gid] = st
	}
	return out
}

// LocalPostcodes returns all known local postcodes for currently registered projects.
func (po *PostOffice) LocalPostcodes(cfg Config) []LocalPostcode {
	projects, err := po.projects()
	if err != nil {
		return nil
	}
	po.mu.Lock()
	defer po.mu.Unlock()
	dirty := false
	out := make([]LocalPostcode, 0, len(projects))
	for _, p := range projects {
		lp, changed := po.ensurePostcodeLocked(cfg, p)
		if changed {
			dirty = true
		}
		out = append(out, lp)
	}
	if dirty {
		_ = po.saveLocked()
	}
	return out
}

// SentOverlay returns local delivery, part-mark, and release status for a sent ngrok letter.
func (po *PostOffice) SentOverlay(mailID string) (LocalSentOverlay, bool) {
	po.mu.Lock()
	defer po.mu.Unlock()
	for _, l := range po.state.Letters {
		if l.MailID != mailID {
			continue
		}
		marks := make(map[string]time.Time, len(l.MarkedParts))
		for k, v := range l.MarkedParts {
			marks[k] = v
		}
		return LocalSentOverlay{
			DeliveredAt: l.DeliveredAt,
			ReadAt:      l.ReadAt,
			Released:    l.Released,
			MarkedParts: marks,
		}, true
	}
	return LocalSentOverlay{}, false
}

func (po *PostOffice) findHeldLocked(grantID, mailID string) int {
	for i := range po.state.Letters {
		if po.state.Letters[i].GrantID == grantID && po.state.Letters[i].MailID == mailID && !po.state.Letters[i].Released {
			return i
		}
	}
	return -1
}
