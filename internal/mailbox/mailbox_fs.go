// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/project"
)

// Envelope is the immutable metadata saved alongside an unpacked incoming letter
// at <project>/biblio/mailbox/in/<mail-id>/envelope.json. Keeping only immutable fields
// ensures multiple devices filing the same Link mail write identical bytes with zero sync conflict.
type Envelope struct {
	V            int       `json:"v"`
	MailID       string    `json:"mail_id"`
	Transport    string    `json:"transport"` // "link" or "ngrok"
	Kind         string    `json:"kind"`      // "letter" or "question"
	From         string    `json:"from,omitempty"`
	FromLabel    string    `json:"from_label,omitempty"`
	FromPostcode string    `json:"from_postcode,omitempty"`
	ToPostcode   string    `json:"to_postcode,omitempty"`
	FromGrant    string    `json:"from_grant,omitempty"`
	InReplyTo    string    `json:"in_reply_to,omitempty"`
	SentAt       time.Time `json:"sent_at"`
	PayloadHash  string    `json:"payload_hash,omitempty"`
}

// SentRecord is the immutable metadata saved when sending a letter at
// <project>/biblio/mailbox/sent/<mail-id>/sent.json.
type SentRecord struct {
	V            int            `json:"v"`
	MailID       string         `json:"mail_id"`
	Transport    string         `json:"transport"` // "link" or "ngrok"
	FromPostcode string         `json:"from_postcode"`
	ToType       string         `json:"to_type"` // "contact" or "reader"
	ToID         string         `json:"to_id"`
	ToLabel      string         `json:"to_label"`
	ToPostcode   string         `json:"to_postcode,omitempty"`
	ToGrant      string         `json:"to_grant,omitempty"`
	InReplyTo    string         `json:"in_reply_to,omitempty"`
	SentAt       time.Time      `json:"sent_at"`
	DraftID      string         `json:"draft_id,omitempty"`
	Manifest     LetterManifest `json:"manifest"`
}

// ReceiptRecord is an immutable Link receipt stored at
// <project>/biblio/mailbox/sent/<mail-id>/receipts/<receipt-mail-id>.json.
type ReceiptRecord struct {
	V      int       `json:"v"`
	MailID string    `json:"mail_id"`
	Kind   string    `json:"kind"` // "delivered", "marked", "read"
	Parts  []string  `json:"parts,omitempty"`
	At     time.Time `json:"at"`
	From   string    `json:"from,omitempty"`
}

// DraftSummary is the renderer-safe view of a draft in <project>/biblio/mailbox/out/<draftId>/.
type DraftSummary struct {
	ProjectID       string        `json:"projectId"`
	DraftID         string        `json:"draftId"`
	Type            string        `json:"type"`
	To              string        `json:"to,omitempty"`
	Title           string        `json:"title"`
	Intent          string        `json:"intent"`
	InReplyTo       string        `json:"inReplyTo,omitempty"`
	Parts           []PartView    `json:"parts"`
	Entities        []DraftEntity `json:"entities,omitempty"`
	Valid           bool          `json:"valid"`
	ValidationError string        `json:"validationError,omitempty"`
}

// PartView is a renderer-safe part entry used in drafts, inbox, and sent views.
type PartView struct {
	Name      string     `json:"name"`
	Kind      string     `json:"kind"`
	MediaType string     `json:"mediaType"`
	Summary   string     `json:"summary"`
	Size      int64      `json:"size"`
	MarkedAt  *time.Time `json:"markedAt,omitempty"`
}

// InboxLetterSummary is the renderer-safe view of an incoming letter or reply in biblio/mailbox/in/.
type InboxLetterSummary struct {
	ProjectID    string     `json:"projectId"`
	MailID       string     `json:"mailId"`
	Transport    string     `json:"transport"`
	Kind         string     `json:"kind"`
	From         string     `json:"from,omitempty"`
	FromLabel    string     `json:"fromLabel,omitempty"`
	FromPostcode string     `json:"fromPostcode,omitempty"`
	FromGrant    string     `json:"fromGrant,omitempty"`
	InReplyTo    string     `json:"inReplyTo,omitempty"`
	SentAt       time.Time  `json:"sentAt"`
	ReceivedAt   time.Time  `json:"receivedAt"`
	Title        string     `json:"title"`
	Type         string     `json:"type"`
	Intent       string     `json:"intent"`
	Parts        []PartView `json:"parts"`
	Unread       bool       `json:"unread"`
}

// SentLetterSummary is the renderer-safe view of a sent letter with receipts, part marks, and replies.
type SentLetterSummary struct {
	ProjectID    string               `json:"projectId"`
	MailID       string               `json:"mailId"`
	Transport    string               `json:"transport"`
	FromPostcode string               `json:"fromPostcode"`
	ToType       string               `json:"toType"`
	ToID         string               `json:"toId"`
	ToLabel      string               `json:"toLabel"`
	ToPostcode   string               `json:"toPostcode,omitempty"`
	ToGrant      string               `json:"toGrant,omitempty"`
	InReplyTo    string               `json:"inReplyTo,omitempty"`
	SentAt       time.Time            `json:"sentAt"`
	Title        string               `json:"title"`
	Type         string               `json:"type"`
	Intent       string               `json:"intent"`
	Parts        []PartView           `json:"parts"`
	DeliveredAt  *time.Time           `json:"deliveredAt,omitempty"`
	ReadAt       *time.Time           `json:"readAt,omitempty"`
	Released     bool                 `json:"released"`
	Replies      []InboxLetterSummary `json:"replies"`
}

// PartContent is returned by ReadInboxPart.
type PartContent struct {
	Kind       string `json:"kind"`
	MediaType  string `json:"mediaType"`
	Text       string `json:"text,omitempty"`
	DataBase64 string `json:"dataBase64,omitempty"`
}

// UnpackToDir validates raw letter bytes and atomically writes envelope.json, manifest.json,
// and every part file into <projectDir>/biblio/mailbox/in/<mailID>/ without following symlinks.
func UnpackToDir(projectDir, mailID string, raw []byte, env Envelope) (LetterManifest, error) {
	if !ValidMailID(mailID) {
		return LetterManifest{}, fmt.Errorf("mailbox: invalid mail id %q", mailID)
	}
	parsed, err := ParseLetter(raw)
	if err != nil {
		return LetterManifest{}, err
	}
	inRoot := filepath.Join(projectDir, biblioDir, "mailbox", "in")
	if err := ensureDirNoSymlink(projectDir, filepath.Join(biblioDir, "mailbox", "in")); err != nil {
		return LetterManifest{}, err
	}
	destDir := filepath.Join(inRoot, mailID)
	if err := ensureDirNoSymlink(inRoot, mailID); err != nil {
		return LetterManifest{}, err
	}
	env.V = LetterFormatVersion
	env.MailID = mailID
	envBytes, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: marshaling envelope: %w", err)
	}
	manifestBytes, err := json.MarshalIndent(parsed.Manifest, "", "  ")
	if err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: marshaling manifest: %w", err)
	}
	if err := atomicfile.Write(filepath.Join(destDir, "envelope.json"), envBytes, 0o644); err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: writing envelope.json: %w", err)
	}
	if err := atomicfile.Write(filepath.Join(destDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: writing manifest.json: %w", err)
	}
	for _, p := range parsed.Manifest.Parts {
		if err := writePartNoSymlink(destDir, p.Name, parsed.Data[p.Name]); err != nil {
			return LetterManifest{}, err
		}
	}
	return parsed.Manifest, nil
}

// WriteReplyToDir files a plain-text reply (from a local or Link reader's write tool)
// into <projectDir>/biblio/mailbox/in/<mailID>/ as a 1-part letter (reply.md).
func WriteReplyToDir(projectDir, mailID, title, text string, env Envelope) (LetterManifest, error) {
	if !ValidMailID(mailID) {
		return LetterManifest{}, fmt.Errorf("mailbox: invalid mail id %q", mailID)
	}
	if title == "" {
		title = "Reply"
	}
	title = truncateUTF8(strings.ReplaceAll(strings.ReplaceAll(title, "\r", " "), "\n", " "), MaxTitleBytes)
	m := LetterManifest{
		V:      LetterFormatVersion,
		Type:   "question",
		Title:  title,
		Intent: "Reply from reader",
		Parts: []LetterPart{{
			Name:      "reply.md",
			Kind:      "text",
			MediaType: "text/markdown",
			Summary:   "Reader reply",
			Size:      int64(len(text)),
		}},
	}
	inRoot := filepath.Join(projectDir, biblioDir, "mailbox", "in")
	if err := ensureDirNoSymlink(projectDir, filepath.Join(biblioDir, "mailbox", "in")); err != nil {
		return LetterManifest{}, err
	}
	destDir := filepath.Join(inRoot, mailID)
	if err := ensureDirNoSymlink(inRoot, mailID); err != nil {
		return LetterManifest{}, err
	}
	env.V = LetterFormatVersion
	env.MailID = mailID
	envBytes, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: marshaling envelope: %w", err)
	}
	manifestBytes, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: marshaling manifest: %w", err)
	}
	if err := atomicfile.Write(filepath.Join(destDir, "envelope.json"), envBytes, 0o644); err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: writing envelope.json: %w", err)
	}
	if err := atomicfile.Write(filepath.Join(destDir, "manifest.json"), manifestBytes, 0o644); err != nil {
		return LetterManifest{}, fmt.Errorf("mailbox: writing manifest.json: %w", err)
	}
	if err := writePartNoSymlink(destDir, "reply.md", []byte(text)); err != nil {
		return LetterManifest{}, err
	}
	return m, nil
}

// WriteSentRecord writes <projectDir>/biblio/mailbox/sent/<mailID>/sent.json atomically.
func WriteSentRecord(projectDir string, rec SentRecord) error {
	if !ValidMailID(rec.MailID) {
		return fmt.Errorf("mailbox: invalid sent mail id %q", rec.MailID)
	}
	rec.V = LetterFormatVersion
	sentRel := filepath.Join(biblioDir, "mailbox", "sent", rec.MailID)
	if err := ensureDirNoSymlink(projectDir, sentRel); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("mailbox: marshaling sent record: %w", err)
	}
	return atomicfile.Write(filepath.Join(projectDir, sentRel, "sent.json"), data, 0o644)
}

// WriteReceiptRecord writes an immutable receipt file under
// <projectDir>/biblio/mailbox/sent/<mailID>/receipts/<receiptID>.json.
func WriteReceiptRecord(projectDir, mailID, receiptID string, rec ReceiptRecord) error {
	if !ValidMailID(mailID) || !ValidMailID(receiptID) {
		return fmt.Errorf("mailbox: invalid receipt ids (%q, %q)", mailID, receiptID)
	}
	rec.V = LetterFormatVersion
	rel := filepath.Join(biblioDir, "mailbox", "sent", mailID, "receipts")
	if err := ensureDirNoSymlink(projectDir, rel); err != nil {
		return err
	}
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("mailbox: marshaling receipt: %w", err)
	}
	return atomicfile.Write(filepath.Join(projectDir, rel, receiptID+".json"), data, 0o644)
}

func ensureDirNoSymlink(base, rel string) error {
	cur := base
	for seg := range strings.SplitSeq(filepath.ToSlash(rel), "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return errors.New("mailbox: invalid directory traversal")
		}
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if os.IsNotExist(err) {
			if err := os.Mkdir(cur, 0o755); err != nil && !os.IsExist(err) {
				return fmt.Errorf("mailbox: creating %s: %w", cur, err)
			}
			continue
		}
		if err != nil {
			return fmt.Errorf("mailbox: stating %s: %w", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("mailbox: refusing symlink or non-directory at %s", cur)
		}
	}
	return nil
}

func writePartNoSymlink(destDir, partName string, data []byte) error {
	if err := ValidPartName(partName); err != nil {
		return err
	}
	parent := filepath.Dir(filepath.FromSlash(partName))
	if parent != "." {
		if err := ensureDirNoSymlink(destDir, parent); err != nil {
			return err
		}
	}
	target := filepath.Join(destDir, filepath.FromSlash(partName))
	if info, err := os.Lstat(target); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || info.IsDir() {
			return fmt.Errorf("mailbox: refusing to overwrite symlink or directory %q", partName)
		}
	}
	if err := atomicfile.Write(target, data, 0o644); err != nil {
		return fmt.Errorf("mailbox: writing part %q: %w", partName, err)
	}
	return nil
}

// ListDrafts scans <project>/biblio/mailbox/out/ for the specified projects and validates each draft.
func ListDrafts(projects []project.Project) []DraftSummary {
	out := make([]DraftSummary, 0)
	for _, p := range projects {
		outDir := filepath.Join(p.Path, biblioDir, "mailbox", "out")
		entries, err := os.ReadDir(outDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") || e.Type()&os.ModeType != os.ModeDir {
				continue
			}
			draftDir := filepath.Join(outDir, e.Name())
			summary := inspectDraft(p.ID, p.Path, e.Name(), draftDir)
			out = append(out, summary)
		}
	}
	return out
}

func inspectDraft(projectID, projectPath, draftID, draftDir string) DraftSummary {
	summary := DraftSummary{
		ProjectID: projectID,
		DraftID:   draftID,
		Parts:     []PartView{},
	}
	// Best-effort read of raw manifest so invalid drafts still show title/to in the UI.
	if raw, err := os.ReadFile(filepath.Join(draftDir, "manifest.json")); err == nil {
		var dm DraftManifest
		if json.Unmarshal(raw, &dm) == nil {
			summary.Type = dm.Type
			summary.To = dm.To
			summary.Title = dm.Title
			summary.Intent = dm.Intent
			summary.InReplyTo = dm.InReplyTo
			summary.Entities = dm.Entities
		}
	}
	_, lm, dm, err := PackDraft(projectPath, draftDir)
	if err != nil {
		summary.Valid = false
		summary.ValidationError = err.Error()
		return summary
	}
	summary.Valid = true
	summary.Type = lm.Type
	summary.To = dm.To
	summary.Title = lm.Title
	summary.Intent = lm.Intent
	summary.InReplyTo = dm.InReplyTo
	summary.Entities = dm.Entities
	summary.Parts = make([]PartView, len(lm.Parts))
	for i, pt := range lm.Parts {
		summary.Parts[i] = PartView{
			Name:      pt.Name,
			Kind:      pt.Kind,
			MediaType: pt.MediaType,
			Summary:   pt.Summary,
			Size:      pt.Size,
		}
	}
	return summary
}

// ListInbox scans <project>/biblio/mailbox/in/ for the specified projects.
// isUnread may be nil; when set it decides whether (projectID, mailID) is currently unread.
func ListInbox(projects []project.Project, isUnread func(projectID, mailID string) bool) []InboxLetterSummary {
	out := make([]InboxLetterSummary, 0)
	for _, p := range projects {
		inDir := filepath.Join(p.Path, biblioDir, "mailbox", "in")
		entries, err := os.ReadDir(inDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") || e.Type()&os.ModeType != os.ModeDir {
				continue
			}
			mailDir := filepath.Join(inDir, e.Name())
			item, ok := readInboxSummary(p.ID, e.Name(), mailDir, isUnread)
			if ok {
				out = append(out, item)
			}
		}
	}
	slices.SortFunc(out, func(a, b InboxLetterSummary) int {
		if b.SentAt.After(a.SentAt) {
			return 1
		}
		if a.SentAt.After(b.SentAt) {
			return -1
		}
		return strings.Compare(a.MailID, b.MailID)
	})
	return out
}

func readInboxSummary(projectID, mailID, mailDir string, isUnread func(projectID, mailID string) bool) (InboxLetterSummary, bool) {
	if ensureRegularNoSymlink(mailDir, "manifest.json") != nil {
		return InboxLetterSummary{}, false
	}
	rawManifest, err := os.ReadFile(filepath.Join(mailDir, "manifest.json"))
	if err != nil {
		return InboxLetterSummary{}, false
	}
	var lm LetterManifest
	if err := json.Unmarshal(rawManifest, &lm); err != nil {
		return InboxLetterSummary{}, false
	}
	var env Envelope
	if ensureRegularNoSymlink(mailDir, "envelope.json") == nil {
		if rawEnv, err := os.ReadFile(filepath.Join(mailDir, "envelope.json")); err == nil {
			_ = json.Unmarshal(rawEnv, &env)
		}
	}
	info, _ := os.Lstat(filepath.Join(mailDir, "manifest.json"))
	receivedAt := env.SentAt
	if info != nil && receivedAt.IsZero() {
		receivedAt = info.ModTime().UTC()
	}
	if info != nil && !info.ModTime().IsZero() {
		receivedAt = info.ModTime().UTC()
	}
	parts := make([]PartView, len(lm.Parts))
	for i, pt := range lm.Parts {
		parts[i] = PartView{
			Name:      pt.Name,
			Kind:      pt.Kind,
			MediaType: pt.MediaType,
			Summary:   pt.Summary,
			Size:      pt.Size,
		}
	}
	unread := false
	if isUnread != nil {
		unread = isUnread(projectID, mailID)
	}
	transport := env.Transport
	if transport == "" {
		transport = "link"
	}
	kind := env.Kind
	if kind == "" {
		kind = "letter"
	}
	return InboxLetterSummary{
		ProjectID:    projectID,
		MailID:       mailID,
		Transport:    transport,
		Kind:         kind,
		From:         env.From,
		FromLabel:    env.FromLabel,
		FromPostcode: env.FromPostcode,
		FromGrant:    env.FromGrant,
		InReplyTo:    env.InReplyTo,
		SentAt:       env.SentAt,
		ReceivedAt:   receivedAt,
		Title:        lm.Title,
		Type:         lm.Type,
		Intent:       lm.Intent,
		Parts:        parts,
		Unread:       unread,
	}, true
}

// ReadInboxPart safely reads a manifested part from <projectDir>/biblio/mailbox/in/<mailID>/<part>.
func ReadInboxPart(projectDir, mailID, partName string) (PartContent, error) {
	if !ValidMailID(mailID) {
		return PartContent{}, fmt.Errorf("mailbox: invalid mail id %q", mailID)
	}
	if err := ValidPartName(partName); err != nil {
		return PartContent{}, err
	}
	mailDir := filepath.Join(projectDir, biblioDir, "mailbox", "in", mailID)
	if err := ensureRealSubpath(projectDir, mailDir); err != nil {
		return PartContent{}, err
	}
	if err := ensureRegularNoSymlink(mailDir, "manifest.json"); err != nil {
		return PartContent{}, fmt.Errorf("mailbox: reading manifest: %w", err)
	}
	rawManifest, err := os.ReadFile(filepath.Join(mailDir, "manifest.json"))
	if err != nil {
		return PartContent{}, fmt.Errorf("mailbox: reading manifest: %w", err)
	}
	var lm LetterManifest
	if err := json.Unmarshal(rawManifest, &lm); err != nil {
		return PartContent{}, fmt.Errorf("mailbox: parsing manifest: %w", err)
	}
	var target *LetterPart
	for i := range lm.Parts {
		if lm.Parts[i].Name == partName {
			target = &lm.Parts[i]
			break
		}
	}
	if target == nil {
		return PartContent{}, ErrPartNotFound
	}
	if err := ensureRegularNoSymlink(mailDir, partName); err != nil {
		return PartContent{}, fmt.Errorf("mailbox: reading part %q: %w", partName, err)
	}
	data, err := os.ReadFile(filepath.Join(mailDir, filepath.FromSlash(partName)))
	if err != nil {
		return PartContent{}, fmt.Errorf("mailbox: reading part %q: %w", partName, err)
	}
	if target.Kind == "image" {
		return PartContent{
			Kind:       "image",
			MediaType:  target.MediaType,
			DataBase64: base64.StdEncoding.EncodeToString(data),
		}, nil
	}
	return PartContent{
		Kind:      "text",
		MediaType: target.MediaType,
		Text:      string(data),
	}, nil
}

// LocalSentOverlay provides daemon-owned delivery/mark/read state for ngrok sent letters.
type LocalSentOverlay struct {
	DeliveredAt *time.Time
	ReadAt      *time.Time
	Released    bool
	MarkedParts map[string]time.Time
}

// ListSent scans <project>/biblio/mailbox/sent/, merges Link receipt files and local post office state,
// and attaches matching replies from biblio/mailbox/in/.
func ListSent(projects []project.Project, localOverlay func(mailID string) (LocalSentOverlay, bool), isUnread func(projectID, mailID string) bool) []SentLetterSummary {
	inbox := ListInbox(projects, isUnread)
	repliesByMail := make(map[string][]InboxLetterSummary)
	for _, item := range inbox {
		if item.InReplyTo != "" {
			repliesByMail[item.InReplyTo] = append(repliesByMail[item.InReplyTo], item)
		}
	}

	out := make([]SentLetterSummary, 0)
	for _, p := range projects {
		sentDir := filepath.Join(p.Path, biblioDir, "mailbox", "sent")
		entries, err := os.ReadDir(sentDir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") || e.Type()&os.ModeType != os.ModeDir {
				continue
			}
			dir := filepath.Join(sentDir, e.Name())
			if ensureRegularNoSymlink(dir, "sent.json") != nil {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(dir, "sent.json"))
			if err != nil {
				continue
			}
			var rec SentRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				continue
			}

			var deliveredAt, readAt *time.Time
			released := false
			marks := map[string]time.Time{}

			// Merge Link receipt files from receipts/.
			if rEntries, err := os.ReadDir(filepath.Join(dir, "receipts")); err == nil {
				for _, re := range rEntries {
					if !re.Type().IsRegular() || !strings.HasSuffix(re.Name(), ".json") {
						continue
					}
					rb, err := os.ReadFile(filepath.Join(dir, "receipts", re.Name()))
					if err != nil {
						continue
					}
					var rr ReceiptRecord
					if json.Unmarshal(rb, &rr) != nil {
						continue
					}
					switch rr.Kind {
					case "delivered":
						if deliveredAt == nil || rr.At.Before(*deliveredAt) {
							t := rr.At
							deliveredAt = &t
						}
					case "read":
						if readAt == nil || rr.At.Before(*readAt) {
							t := rr.At
							readAt = &t
						}
						released = true
					case "marked":
						for _, part := range rr.Parts {
							if prev, ok := marks[part]; !ok || rr.At.Before(prev) {
								marks[part] = rr.At
							}
						}
					}
				}
			}

			// Merge local post office state (for ngrok transport).
			if localOverlay != nil {
				if ov, ok := localOverlay(rec.MailID); ok {
					if ov.DeliveredAt != nil {
						deliveredAt = ov.DeliveredAt
					}
					if ov.ReadAt != nil {
						readAt = ov.ReadAt
					}
					released = released || ov.Released
					for part, at := range ov.MarkedParts {
						if prev, exists := marks[part]; !exists || at.Before(prev) {
							marks[part] = at
						}
					}
				}
			}

			parts := make([]PartView, len(rec.Manifest.Parts))
			for i, pt := range rec.Manifest.Parts {
				pv := PartView{
					Name:      pt.Name,
					Kind:      pt.Kind,
					MediaType: pt.MediaType,
					Summary:   pt.Summary,
					Size:      pt.Size,
				}
				if at, ok := marks[pt.Name]; ok {
					t := at
					pv.MarkedAt = &t
				}
				parts[i] = pv
			}
			replies := repliesByMail[rec.MailID]
			if replies == nil {
				replies = []InboxLetterSummary{}
			}
			out = append(out, SentLetterSummary{
				ProjectID:    p.ID,
				MailID:       rec.MailID,
				Transport:    rec.Transport,
				FromPostcode: rec.FromPostcode,
				ToType:       rec.ToType,
				ToID:         rec.ToID,
				ToLabel:      rec.ToLabel,
				ToPostcode:   rec.ToPostcode,
				ToGrant:      rec.ToGrant,
				InReplyTo:    rec.InReplyTo,
				SentAt:       rec.SentAt,
				Title:        rec.Manifest.Title,
				Type:         rec.Manifest.Type,
				Intent:       rec.Manifest.Intent,
				Parts:        parts,
				DeliveredAt:  deliveredAt,
				ReadAt:       readAt,
				Released:     released,
				Replies:      replies,
			})
		}
	}
	slices.SortFunc(out, func(a, b SentLetterSummary) int {
		if b.SentAt.After(a.SentAt) {
			return 1
		}
		if a.SentAt.After(b.SentAt) {
			return -1
		}
		return strings.Compare(a.MailID, b.MailID)
	})
	return out
}
