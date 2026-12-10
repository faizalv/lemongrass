// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/project"
)

func setupPostOffice(t *testing.T) (*PostOffice, Config, Grant, project.Project, string, string) {
	t.Helper()
	home := t.TempDir()
	projDir := t.TempDir()
	proj := project.Project{ID: "proj-alpha", Name: "alpha-app", Path: projDir}
	_, hash, err := MintToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	grant := Grant{
		ID:        "grant-1",
		Label:     "Bob",
		ExpiresAt: now.Add(30 * 24 * time.Hour),
		CreatedAt: now,
		TokenHash: hash,
	}
	cfg := Config{
		Projects: []ProjectAlias{{Alias: "alpha-app", ProjectID: proj.ID}},
		Grants:   []Grant{grant},
	}
	statePath := filepath.Join(home, "mailbox-state.json")
	blobsDir := filepath.Join(home, "mailbox-blobs")
	po, err := NewPostOffice(statePath, blobsDir, func() ([]project.Project, error) {
		return []project.Project{proj}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	po.SetClock(func() time.Time { return now })
	return po, cfg, grant, proj, statePath, blobsDir
}

func writeSampleDraft(t *testing.T, projDir, draftID string, bigBody string) {
	t.Helper()
	draftDir := filepath.Join(projDir, "biblio/mailbox/out", draftID)
	writeFile(t, filepath.Join(draftDir, "handover.md"), []byte(bigBody))
	writeFile(t, filepath.Join(draftDir, "shot.png"), makeTinyPNG(t))
	dm, _ := json.Marshal(DraftManifest{
		V:      1,
		Type:   "handover",
		Title:  "Alpha handover",
		Intent: "Review current build state.",
		Parts: []DraftPart{
			{Name: "handover.md", Summary: "Status and steps"},
			{Name: "shot.png", Summary: "Dialog capture"},
		},
	})
	writeFile(t, filepath.Join(draftDir, "manifest.json"), dm)
}

func TestPostOfficeWalkthroughAndRestartPersistence(t *testing.T) {
	po, cfg, grant, proj, statePath, blobsDir := setupPostOffice(t)

	// Empty inbox & postcodes before any letter is sent.
	if pc, err := po.Postcodes(cfg, grant); err != nil || pc != "No postcodes available yet." {
		t.Fatalf("empty postcodes: %q err=%v", pc, err)
	}
	if res, err := po.Read(cfg, grant, "", 0); err != nil || res.Text != "No unread mail." {
		t.Fatalf("empty inbox: %+v err=%v", res, err)
	}

	// Queue a letter with >16 KiB text part to verify paging.
	longText := strings.Repeat("line of handover details\n", 900)
	writeSampleDraft(t, proj.Path, "d1", longText)
	sent, err := po.QueueLetter(cfg, proj, "d1", grant)
	if err != nil {
		t.Fatalf("QueueLetter: %v", err)
	}
	if !ValidPostcode(sent.FromPostcode) {
		t.Fatalf("invalid postcode %q", sent.FromPostcode)
	}

	// Postcodes now includes the sending project.
	pc, err := po.Postcodes(cfg, grant)
	if err != nil || pc != sent.FromPostcode+" alpha-app" {
		t.Fatalf("postcodes after send: %q err=%v", pc, err)
	}

	// Listing inbox does NOT mark delivered.
	inbox, err := po.Read(cfg, grant, "", 0)
	if err != nil || !strings.Contains(inbox.Text, sent.MailID) || !strings.Contains(inbox.Text, "(0/2 parts read)") {
		t.Fatalf("unexpected inbox: %q err=%v", inbox.Text, err)
	}
	if ov, ok := po.SentOverlay(sent.MailID); !ok || ov.DeliveredAt != nil {
		t.Fatalf("inbox listing should not set DeliveredAt: %+v", ov)
	}

	// Reading receipt sets DeliveredAt.
	receipt, err := po.Read(cfg, grant, sent.MailID, 0)
	if err != nil || !strings.Contains(receipt.Text, "title: Alpha handover") || !strings.Contains(receipt.Text, "- handover.md") {
		t.Fatalf("unexpected receipt: %q err=%v", receipt.Text, err)
	}
	if ov, ok := po.SentOverlay(sent.MailID); !ok || ov.DeliveredAt == nil {
		t.Fatalf("receipt read should set DeliveredAt: %+v", ov)
	}

	// Read first page of text part, verify cut marker.
	p1, err := po.Read(cfg, grant, sent.MailID+"/handover.md", 0)
	if err != nil || !strings.Contains(p1.Text, "[cut:") {
		t.Fatalf("expected paged cut marker, got len=%d err=%v", len(p1.Text), err)
	}
	// Read image part.
	img, err := po.Read(cfg, grant, sent.MailID+"/shot.png", 0)
	if err != nil || img.MIME != "image/png" || len(img.Image) == 0 {
		t.Fatalf("image part failed: mime=%q len=%d err=%v", img.MIME, len(img.Image), err)
	}

	// Mark one part read.
	msg, err := po.Mark(grant, sent.MailID, []string{"handover.md"}, false)
	if err != nil || !strings.Contains(msg, "Marked 1 part(s) read") || !strings.Contains(msg, "(1/2 read)") {
		t.Fatalf("mark part: %q err=%v", msg, err)
	}

	// Simulate daemon restart: reload PostOffice from mailbox-state.json.
	po2, err := NewPostOffice(statePath, blobsDir, func() ([]project.Project, error) {
		return []project.Project{proj}, nil
	})
	if err != nil {
		t.Fatalf("reload PostOffice: %v", err)
	}
	receipt2, err := po2.Read(cfg, grant, sent.MailID, 0)
	if err != nil || !strings.Contains(receipt2.Text, "text, read)") {
		t.Fatalf("mark not persisted across restart: %q err=%v", receipt2.Text, err)
	}

	// Write a reply to the permitted postcode.
	replyCalled := false
	po2.OnReply = func(projectID, mailID string) {
		if projectID == proj.ID && ValidMailID(mailID) {
			replyCalled = true
		}
	}
	wMsg, err := po2.Write(cfg, grant, sent.FromPostcode, "Looks good, one question about step 2.", sent.MailID)
	if err != nil || !strings.Contains(wMsg, "Sent to postcode "+sent.FromPostcode) {
		t.Fatalf("Write reply: %q err=%v", wMsg, err)
	}
	if !replyCalled {
		t.Fatal("OnReply callback not invoked")
	}
	totalUnread, byProj := po2.UnreadSummary()
	if totalUnread != 1 || byProj[proj.ID] != 1 {
		t.Fatalf("unexpected unread summary: total=%d byProj=%+v", totalUnread, byProj)
	}

	// Mark all releases the letter and deletes the blob.
	doneMsg, err := po2.Mark(grant, sent.MailID, nil, true)
	if err != nil || doneMsg != "Marked "+sent.MailID+" done and released." {
		t.Fatalf("mark all: %q err=%v", doneMsg, err)
	}
	if res, err := po2.Read(cfg, grant, "", 0); err != nil || res.Text != "No unread mail." {
		t.Fatalf("expected empty inbox after release: %+v err=%v", res, err)
	}
	if _, err := po2.Read(cfg, grant, sent.MailID, 0); err == nil {
		t.Fatal("released letter should no longer be readable")
	}

	// Sent view merges delivered/marked/read status and attaches the reply.
	sentList := ListSent([]project.Project{proj}, po2.SentOverlay, po2.IsLocalUnread)
	if len(sentList) != 1 {
		t.Fatalf("expected 1 sent item, got %d", len(sentList))
	}
	if !sentList[0].Released || sentList[0].ReadAt == nil || sentList[0].DeliveredAt == nil {
		t.Fatalf("missing status on sent item: %+v", sentList[0])
	}
	if len(sentList[0].Replies) != 1 || !sentList[0].Replies[0].Unread {
		t.Fatalf("expected 1 unread reply attached to sent item: %+v", sentList[0].Replies)
	}
}

func TestPostOfficeReplyFiltersRotationAndManyAddresses(t *testing.T) {
	po, cfg, grant, proj, _, _ := setupPostOffice(t)
	po.ReplyRateLimit = 2
	po.ReplyQuotaBytes = 60
	po.ManyAddrLimit = 3

	writeSampleDraft(t, proj.Path, "d1", "hello\n")
	sent, err := po.QueueLetter(cfg, proj, "d1", grant)
	if err != nil {
		t.Fatal(err)
	}

	// Disallowed postcode rejected.
	if _, err := po.Write(cfg, grant, "zzzzzzzz", "hi", ""); err == nil || !strings.Contains(err.Error(), "may not write") {
		t.Fatalf("expected postcode denial, got %v", err)
	}

	// >48 KiB reply rejected.
	if _, err := po.Write(cfg, grant, sent.FromPostcode, strings.Repeat("a", MaxReplyBytes+1), ""); err == nil || !strings.Contains(err.Error(), "48 KiB") {
		t.Fatalf("expected 48 KiB cap error, got %v", err)
	}

	// Invalid params when mark has neither parts nor all.
	if _, err := po.Mark(grant, sent.MailID, nil, false); !errors.Is(err, ErrInvalidParams) {
		t.Fatalf("expected ErrInvalidParams, got %v", err)
	}

	// Storage quota enforcement (60 bytes max).
	if _, err := po.Write(cfg, grant, sent.FromPostcode, strings.Repeat("x", 40), ""); err != nil {
		t.Fatalf("first reply failed: %v", err)
	}
	if _, err := po.Write(cfg, grant, sent.FromPostcode, strings.Repeat("y", 30), ""); err == nil || !strings.Contains(err.Error(), "quota") {
		t.Fatalf("expected quota error, got %v", err)
	}

	// Raise quota and test rate limit (limit = 2, already sent 1).
	po.ReplyQuotaBytes = 1000
	if _, err := po.Write(cfg, grant, sent.FromPostcode, "second", ""); err != nil {
		t.Fatalf("second reply failed: %v", err)
	}
	if _, err := po.Write(cfg, grant, sent.FromPostcode, "third", ""); err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("expected rate limit error, got %v", err)
	}

	// Many-addresses notice triggers at threshold 3 (loopback ignored).
	noticeRaised := false
	po.OnManyAddress = func(gid string, count int) {
		if gid == grant.ID && count == 3 {
			noticeRaised = true
		}
	}
	po.RecordClientAddr(grant.ID, "127.0.0.1:1234")
	po.RecordClientAddr(grant.ID, "203.0.113.1")
	po.RecordClientAddr(grant.ID, "203.0.113.2")
	if len(po.Notices()) != 0 {
		t.Fatalf("notice raised too early: %+v", po.Notices())
	}
	po.RecordClientAddr(grant.ID, "203.0.113.3")
	if !noticeRaised || len(po.Notices()) != 1 {
		t.Fatalf("expected many_addresses notice, raised=%v notices=%+v", noticeRaised, po.Notices())
	}

	// Token rotation keeps held letters & permitted postcodes, and clears many_addresses notice.
	if err := po.ReconcileConfig(cfg); err != nil {
		t.Fatal(err)
	}
	_, newHash, _ := MintToken()
	cfg.Grants[0].TokenHash = newHash
	grant.TokenHash = newHash
	if err := po.ReconcileConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if len(po.Notices()) != 0 {
		t.Fatalf("expected rotation to clear many_addresses notice, got %+v", po.Notices())
	}
	if res, err := po.Read(cfg, grant, "", 0); err != nil || !strings.Contains(res.Text, sent.MailID) {
		t.Fatalf("held letter lost on rotation: %q err=%v", res.Text, err)
	}
}
