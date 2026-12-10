// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksvc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/linksync"
	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/project"
)

type daemonHarness struct {
	svc  *Service
	sock string
	proj project.Project
}

func startDaemon(t *testing.T, proj project.Project, origin string) *daemonHarness {
	t.Helper()
	home := t.TempDir()
	svc, err := NewService(
		filepath.Join(home, "link.json"),
		filepath.Join(home, "link-state.json"),
		func() ([]project.Project, error) { return []project.Project{proj}, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetGitOriginFunc(func(string) string { return origin })
	svc.SetAppSocketPath(func() string { return "" })

	sock := filepath.Join(home, "link.sock")
	l, err := ipc.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan struct{})
	go func() {
		svc.Run(ctx)
		close(runDone)
	}()
	go svc.Serve(l)
	t.Cleanup(func() {
		cancel()
		l.Close()
		<-runDone
	})
	return &daemonHarness{svc: svc, sock: sock, proj: proj}
}

func (d *daemonHarness) callRaw(t *testing.T, payload map[string]any) []byte {
	t.Helper()
	conn, err := ipc.Dial(d.sock, 5*time.Second)
	if err != nil {
		t.Fatalf("dial link.sock: %v", err)
	}
	defer conn.Close()
	if err := json.NewEncoder(conn).Encode(payload); err != nil {
		t.Fatalf("encode req: %v", err)
	}
	var raw json.RawMessage
	if err := json.NewDecoder(conn).Decode(&raw); err != nil {
		t.Fatalf("decode resp: %v", err)
	}
	// Security boundary: IPC must NEVER leak private keys or session tokens.
	s := string(raw)
	if strings.Contains(s, "private_key") || strings.Contains(s, "session_token") || strings.Contains(s, "sess_") {
		t.Fatalf("IPC response leaked secret material: %s", s)
	}
	return raw
}

func (d *daemonHarness) callOK(t *testing.T, payload map[string]any) map[string]any {
	t.Helper()
	raw := d.callRaw(t, payload)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if ok, _ := out["ok"].(bool); !ok {
		t.Fatalf("op %v failed: %s", payload["op"], string(raw))
	}
	return out
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func writeRel(t *testing.T, root, rel string, data []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLinkDaemonJoinApproveDevicesGrantsAndMultiDeviceSync(t *testing.T) {
	srv := newFakeLinkServer()
	defer srv.Close()

	invite := srv.addInvite("alice@example.com", "Alice")
	origin := "github.com/acme/alpha"

	projA := project.Project{ID: "p-a", Name: "alpha", Path: t.TempDir()}
	projB := project.Project{ID: "p-b", Name: "alpha", Path: t.TempDir()}
	devA := startDaemon(t, projA, origin)
	devB := startDaemon(t, projB, origin)

	// Device A joins via invite code.
	joinResp := devA.callOK(t, map[string]any{
		"op":          "join",
		"invite_code": invite,
		"device_name": "desk-a",
		"server_url":  srv.URL(),
	})
	stA := joinResp["status"].(map[string]any)
	accID := stA["accountId"].(string)
	waitUntil(t, 3*time.Second, "devA WS connected", func() bool { return devA.svc.Status().Connected })

	// Device B requests enrollment, Device A approves with code, Device B polls.
	reqResp := devB.callOK(t, map[string]any{
		"op":          "device_request",
		"account_id":  accID,
		"device_name": "laptop-b",
		"server_url":  srv.URL(),
	})
	code := reqResp["pending"].(map[string]any)["code"].(string)
	devA.callOK(t, map[string]any{"op": "device_approve", "code": code})
	pollResp := devB.callOK(t, map[string]any{"op": "device_poll"})
	if !pollResp["approved"].(bool) {
		t.Fatalf("expected device_poll approved=true, got %+v", pollResp)
	}
	waitUntil(t, 3*time.Second, "devB WS connected", func() bool { return devB.svc.Status().Connected })

	// Devices list shows both devices without private keys.
	devsResp := devA.callOK(t, map[string]any{"op": "devices_list"})
	if len(devsResp["devices"].([]any)) != 2 {
		t.Fatalf("expected 2 devices, got %+v", devsResp["devices"])
	}

	// Reader grants: create, list, rotate, revoke.
	exp := time.Now().UTC().Add(7 * 24 * time.Hour).Format(time.RFC3339)
	gResp := devA.callOK(t, map[string]any{"op": "grant_create", "label": "Reviewer", "expires_at": exp})
	grantID := gResp["grant"].(map[string]any)["id"].(string)
	tok1 := gResp["token"].(string)
	if !strings.HasPrefix(tok1, "slk_") {
		t.Fatalf("unexpected grant token: %q", tok1)
	}
	rotResp := devA.callOK(t, map[string]any{"op": "grant_rotate", "grant_id": grantID})
	tok2 := rotResp["token"].(string)
	if tok2 == tok1 || !strings.HasPrefix(tok2, "slk_") {
		t.Fatalf("rotate did not mint new token: tok1=%q tok2=%q", tok1, tok2)
	}
	devA.callOK(t, map[string]any{"op": "grant_revoke", "grant_id": grantID})

	// Multi-device biblio/ sync: drift merge, content conflict, binary conflict, delete-modify, oversize skip, pruned base.
	writeRel(t, projA.Path, "biblio/books/guide/intro.md", []byte("line1\nline2\nline3\nline4\nline5\n"))
	writeRel(t, projA.Path, "biblio/books/guide/delmod.md", []byte("orig\n"))
	writeRel(t, projA.Path, "biblio/scratchpad/t1/asset.bin", []byte{0x00, 0x01, 0x02})

	devA.callOK(t, map[string]any{"op": "sync_attach", "project_id": projA.ID})
	devA.callOK(t, map[string]any{"op": "sync_run", "project_id": projA.ID})

	// Device B auto-matches by origin, attaches, sees ahead=true, and pulls v1.
	matchResp := devB.callOK(t, map[string]any{"op": "sync_auto_match", "project_id": projB.ID})
	if matchResp["match"] == nil {
		t.Fatalf("expected auto-match by origin %q", origin)
	}
	devB.callOK(t, map[string]any{"op": "sync_attach", "project_id": projB.ID})
	chk := devB.callOK(t, map[string]any{"op": "sync_check", "project_id": projB.ID})
	if !chk["ahead"].(bool) {
		t.Fatalf("expected server ahead on devB: %+v", chk)
	}
	devB.callOK(t, map[string]any{"op": "sync_run", "project_id": projB.ID})

	// Non-overlapping drift merge: A edits line1, B edits line5 -> clean merge to v3.
	writeRel(t, projA.Path, "biblio/books/guide/intro.md", []byte("LINE1\nline2\nline3\nline4\nline5\n"))
	devA.callOK(t, map[string]any{"op": "sync_run", "project_id": projA.ID})
	writeRel(t, projB.Path, "biblio/books/guide/intro.md", []byte("line1\nline2\nline3\nline4\nLINE5\n"))
	driftRes := devB.callOK(t, map[string]any{"op": "sync_run", "project_id": projB.ID})
	if !driftRes["result"].(map[string]any)["pushed"].(bool) {
		t.Fatalf("expected drift merge to push cleanly: %+v", driftRes)
	}
	gotIntro, _ := os.ReadFile(filepath.Join(projB.Path, "biblio/books/guide/intro.md"))
	if string(gotIntro) != "LINE1\nline2\nline3\nline4\nLINE5\n" {
		t.Fatalf("unexpected merged intro.md: %q", string(gotIntro))
	}

	// Bring A up to v3, then create content + binary + delete-modify conflicts.
	devA.callOK(t, map[string]any{"op": "sync_run", "project_id": projA.ID})
	writeRel(t, projA.Path, "biblio/books/guide/intro.md", []byte("FROM-A\nline2\nline3\nline4\nLINE5\n"))
	writeRel(t, projA.Path, "biblio/scratchpad/t1/asset.bin", []byte{0x00, 0xAA, 0xBB})
	os.Remove(filepath.Join(projA.Path, "biblio/books/guide/delmod.md"))
	devA.callOK(t, map[string]any{"op": "sync_run", "project_id": projA.ID})

	writeRel(t, projB.Path, "biblio/books/guide/intro.md", []byte("FROM-B\nline2\nline3\nline4\nLINE5\n"))
	writeRel(t, projB.Path, "biblio/scratchpad/t1/asset.bin", []byte{0x00, 0xCC, 0xDD})
	writeRel(t, projB.Path, "biblio/books/guide/delmod.md", []byte("edited by B\n"))

	// Oversize >50 MiB file on B must be skipped without failing sync.
	bigPath := filepath.Join(projB.Path, "biblio/scratchpad/t1/huge.bin")
	bf, _ := os.Create(bigPath)
	_ = bf.Truncate(link.MaxObjectFileSize + 100)
	bf.Close()

	confRes := devB.callOK(t, map[string]any{"op": "sync_run", "project_id": projB.ID})["result"].(map[string]any)
	if confRes["pushed"].(bool) {
		t.Fatal("push must be blocked while content and binary conflicts exist")
	}
	if len(confRes["conflicts"].([]any)) != 3 {
		t.Fatalf("expected 3 conflicts (content, binary, delete-modify), got %+v", confRes["conflicts"])
	}
	if len(confRes["skippedFiles"].([]any)) != 1 {
		t.Fatalf("expected 1 skipped oversize file, got %+v", confRes["skippedFiles"])
	}
	// A subsequent sync attempt before resolving must fail and refuse push.
	rawBlocked := devB.callRaw(t, map[string]any{"op": "sync_run", "project_id": projB.ID})
	if !strings.Contains(string(rawBlocked), "unresolved conflict") {
		t.Fatalf("expected unresolved conflict refusal, got %s", string(rawBlocked))
	}

	// Resolve content + binary conflicts (leave delete-modify kept file untouched), push succeeds.
	writeRel(t, projB.Path, "biblio/books/guide/intro.md", []byte("RESOLVED\nline2\nline3\nline4\nLINE5\n"))
	os.Remove(filepath.Join(projB.Path, "biblio/scratchpad/t1/asset.theirs.bin"))
	resPush := devB.callOK(t, map[string]any{"op": "sync_run", "project_id": projB.ID})["result"].(map[string]any)
	if !resPush["pushed"].(bool) {
		t.Fatalf("expected push after resolving conflicts: %+v", resPush)
	}

	// Pruned base test: A pushes 22 versions so B's base falls off the 20-version retention window.
	devA.callOK(t, map[string]any{"op": "sync_run", "project_id": projA.ID})
	for i := 0; i < 22; i++ {
		writeRel(t, projA.Path, "biblio/books/guide/counter.md", []byte(strings.Repeat("x", i+1)+"\n"))
		devA.callOK(t, map[string]any{"op": "sync_run", "project_id": projA.ID})
	}
	// B syncs with pruned base and receives latest counter.md cleanly.
	devB.callOK(t, map[string]any{"op": "sync_run", "project_id": projB.ID})
	gotCounter, _ := os.ReadFile(filepath.Join(projB.Path, "biblio/books/guide/counter.md"))
	if len(gotCounter) != 23 {
		t.Fatalf("pruned base sync failed, got len=%d", len(gotCounter))
	}
	_ = linksync.ConflictContent
}

func TestTwoAccountMultiDeviceMailReceiptsAndValidation(t *testing.T) {
	srv := newFakeLinkServer()
	defer srv.Close()

	invAlice := srv.addInvite("alice@example.com", "Alice")
	invBob := srv.addInvite("bob@example.com", "Bob")

	projAlice := project.Project{ID: "p-alice", Name: "sender-app", Path: t.TempDir()}
	projBob1 := project.Project{ID: "p-bob-1", Name: "receiver-app", Path: t.TempDir()}
	projBob2 := project.Project{ID: "p-bob-2", Name: "receiver-app", Path: t.TempDir()}

	alice := startDaemon(t, projAlice, "github.com/acme/sender-app")
	bob1 := startDaemon(t, projBob1, "github.com/acme/receiver-app")
	bob2 := startDaemon(t, projBob2, "github.com/acme/receiver-app")

	// Alice joins, Bob device 1 joins, Bob device 2 joins via approval.
	aliceJoin := alice.callOK(t, map[string]any{"op": "join", "invite_code": invAlice, "device_name": "alice-desk", "server_url": srv.URL()})
	aliceID := aliceJoin["status"].(map[string]any)["accountId"].(string)
	bobJoin := bob1.callOK(t, map[string]any{"op": "join", "invite_code": invBob, "device_name": "bob-desk", "server_url": srv.URL()})
	bobID := bobJoin["status"].(map[string]any)["accountId"].(string)

	reqB2 := bob2.callOK(t, map[string]any{"op": "device_request", "account_id": bobID, "device_name": "bob-laptop", "server_url": srv.URL()})
	bob1.callOK(t, map[string]any{"op": "device_approve", "code": reqB2["pending"].(map[string]any)["code"]})
	bob2.callOK(t, map[string]any{"op": "device_poll"})

	waitUntil(t, 3*time.Second, "all three daemons connected with served postcodes", func() bool {
		return alice.svc.Status().Connected && len(alice.svc.Status().ServedPostcodes) == 1 &&
			bob1.svc.Status().Connected && len(bob1.svc.Status().ServedPostcodes) == 1 &&
			bob2.svc.Status().Connected && len(bob2.svc.Status().ServedPostcodes) == 1
	})

	// Bob1 and Bob2 must reuse the exact same postcode via 409 upstream reuse.
	bobPC1 := bob1.svc.Status().ServedPostcodes[0]
	bobPC2 := bob2.svc.Status().ServedPostcodes[0]
	if bobPC1 != bobPC2 {
		t.Fatalf("expected Bob's two devices to share postcode via 409 reuse: %q vs %q", bobPC1, bobPC2)
	}

	// Mutual contact pairing by email + postcode sharing.
	alice.callOK(t, map[string]any{"op": "contact_add", "email": "bob@example.com"})
	cBob := bob1.callOK(t, map[string]any{"op": "contact_add", "email": "alice@example.com"})
	if !cBob["contact"].(map[string]any)["paired"].(bool) {
		t.Fatalf("expected mutual pairing: %+v", cBob)
	}
	bob1.callOK(t, map[string]any{"op": "postcode_share", "postcode_id": bobPC1, "peer": aliceID})

	// Alice sees Bob's shared postcode.
	sharedResp := alice.callOK(t, map[string]any{"op": "contact_postcodes", "peer": bobID})
	if len(sharedResp["postcodes"].([]any)) != 1 {
		t.Fatalf("expected 1 shared postcode from Bob: %+v", sharedResp)
	}

	// Alice drafts and sends a letter to Bob's postcode.
	draftDir := filepath.Join(projAlice.Path, "biblio/mailbox/out/d-handover")
	writeRel(t, draftDir, "handover.md", []byte("# Handover\nReady for review.\n"))
	dm, _ := json.Marshal(mailbox.DraftManifest{
		V:      1,
		Type:   "handover",
		Title:  "Release readiness",
		Intent: "Please review before shipping.",
		Parts:  []mailbox.DraftPart{{Name: "handover.md", Summary: "Checklist"}},
	})
	writeRel(t, draftDir, "manifest.json", dm)

	sendResp := alice.callOK(t, map[string]any{
		"op":          "mail_send",
		"project_id":  projAlice.ID,
		"draft_id":    "d-handover",
		"to_type":     "contact",
		"to_account":  bobID,
		"to_postcode": bobPC1,
		"to_label":    "Bob",
	})
	mailID := sendResp["mailId"].(string)

	// BOTH Bob1 and Bob2 are online serving bobPC1 -> both must unpack into biblio/mailbox/in/<mailID>/!
	waitUntil(t, 4*time.Second, "both Bob devices receive and unpack letter", func() bool {
		_, err1 := os.Stat(filepath.Join(projBob1.Path, "biblio/mailbox/in", mailID, "handover.md"))
		_, err2 := os.Stat(filepath.Join(projBob2.Path, "biblio/mailbox/in", mailID, "handover.md"))
		return err1 == nil && err2 == nil
	})
	if bob1.svc.Status().UnreadCount != 1 || bob2.svc.Status().UnreadCount != 1 {
		t.Fatalf("expected unread=1 on both Bob devices: b1=%d b2=%d", bob1.svc.Status().UnreadCount, bob2.svc.Status().UnreadCount)
	}

	// Alice must receive the delivered receipt from Bob's ack.
	waitUntil(t, 4*time.Second, "Alice receives delivered receipt", func() bool {
		sent := mailbox.ListSent([]project.Project{projAlice}, nil, nil)
		return len(sent) == 1 && sent[0].DeliveredAt != nil
	})

	// Bob1 opens the letter -> unread drops to 0 and Alice receives the read receipt.
	bob1.callOK(t, map[string]any{"op": "mail_mark_read", "project_id": projBob1.ID, "mail_id": mailID})
	if bob1.svc.Status().UnreadCount != 0 {
		t.Fatalf("expected unread=0 after mark_read, got %d", bob1.svc.Status().UnreadCount)
	}
	waitUntil(t, 4*time.Second, "Alice receives read receipt", func() bool {
		sent := mailbox.ListSent([]project.Project{projAlice}, nil, nil)
		return len(sent) == 1 && sent[0].ReadAt != nil
	})

	// Malformed payload (valid hash, bad binary payload) -> rejected, not unpacked, recorded in notices, dismissible.
	badPayload := []byte{0x00, 0xFF, 0xFE, 0x01}
	badMailID := link.NewID()
	srv.injectMail(link.MailHeader{
		Versioned:    link.Current(),
		ID:           badMailID,
		From:         aliceID,
		FromDevice:   alice.svc.Status().DeviceID,
		To:           bobID,
		Kind:         link.MailLetter,
		CreatedAt:    time.Now().UTC(),
		PayloadSize:  int64(len(badPayload)),
		PayloadHash:  link.HashContent(badPayload),
		FromPostcode: alice.svc.Status().ServedPostcodes[0],
		ToPostcode:   bobPC1,
	}, badPayload)
	waitUntil(t, 3*time.Second, "Bob records rejection notice", func() bool {
		return len(bob1.svc.Status().Notices) > 0
	})
	if _, err := os.Stat(filepath.Join(projBob1.Path, "biblio/mailbox/in", badMailID)); !os.IsNotExist(err) {
		t.Fatal("malformed mail must not be unpacked into biblio/mailbox/in/")
	}
	bob1.callOK(t, map[string]any{"op": "dismiss_notice", "mail_id": badMailID})
	if len(bob1.svc.Status().Notices) != 0 {
		t.Fatalf("dismiss_notice did not clear notice: %+v", bob1.svc.Status().Notices)
	}

	// Link reader question (reply from MCP write tool) is filed into biblio/mailbox/in/ and triggers link_hint.
	appSock := filepath.Join(t.TempDir(), "app.sock")
	appLn, err := ipc.Listen(appSock)
	if err != nil {
		t.Fatal(err)
	}
	defer appLn.Close()
	hintCh := make(chan map[string]any, 4)
	go func() {
		for {
			c, err := appLn.Accept()
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.NewDecoder(c).Decode(&m)
			_, _ = c.Write([]byte("{\"ok\":true}\n"))
			_ = c.Close()
			if m["op"] == "link_hint" {
				hintCh <- m
			}
		}
	}()
	alice.svc.SetAppSocketPath(func() string { return appSock })

	exp := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	gResp := alice.callOK(t, map[string]any{"op": "grant_create", "label": "ExternalReader", "expires_at": exp})
	grantID := gResp["grant"].(map[string]any)["id"].(string)

	// Send letter to Link reader grant.
	rSend := alice.callOK(t, map[string]any{
		"op":         "mail_send",
		"project_id": projAlice.ID,
		"draft_id":   "d-handover",
		"to_type":    "reader",
		"to_grant":   grantID,
		"to_label":   "ExternalReader",
	})
	readerMailID := rSend["mailId"].(string)

	// Simulate reader writing back via Link MCP `write` tool -> MailQuestion to Alice's postcode.
	qPayload, _ := link.Encode(link.ReaderQuestion{
		Versioned:  link.Current(),
		GrantID:    grantID,
		GrantLabel: "ExternalReader",
		Question:   "Quick question about step 3.",
		AskedAt:    time.Now().UTC(),
	})
	qID := link.NewID()
	srv.injectMail(link.MailHeader{
		Versioned:   link.Current(),
		ID:          qID,
		From:        aliceID,
		FromDevice:  alice.svc.Status().DeviceID,
		To:          aliceID,
		Kind:        link.MailQuestion,
		InReplyTo:   readerMailID,
		CreatedAt:   time.Now().UTC(),
		PayloadSize: int64(len(qPayload)),
		PayloadHash: link.HashContent(qPayload),
		FromGrant:   grantID,
		ToPostcode:  alice.svc.Status().ServedPostcodes[0],
	}, qPayload)

	waitUntil(t, 3*time.Second, "Alice files reader reply", func() bool {
		_, err := os.Stat(filepath.Join(projAlice.Path, "biblio/mailbox/in", qID, "reply.md"))
		return err == nil
	})
	select {
	case h := <-hintCh:
		if h["kind"] != "reply" || h["mail_id"] != qID || h["project_id"] != projAlice.ID || h["project_name"] != projAlice.Name {
			t.Fatalf("unexpected link_hint: %+v", h)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for link_hint on app.sock")
	}

	// Verify Sent view attaches the reader reply to the sent reader letter.
	sentAlice := mailbox.ListSent([]project.Project{projAlice}, nil, nil)
	foundReply := false
	for _, s := range sentAlice {
		if s.MailID == readerMailID && len(s.Replies) == 1 && s.Replies[0].MailID == qID {
			foundReply = true
		}
	}
	if !foundReply {
		t.Fatalf("reader reply not attached to sent letter %s: %+v", readerMailID, sentAlice)
	}
}

func TestLinkDaemonSyncProgressHintsAndErrorRecovery(t *testing.T) {
	srv := newFakeLinkServer()
	defer srv.Close()

	proj := project.Project{ID: "p-prog", Name: "Progress Demo", Path: t.TempDir()}
	for i := range 8 {
		writeRel(t, proj.Path, fmt.Sprintf("biblio/books/demo/file%02d.md", i), fmt.Appendf(nil, "content %d\n", i))
	}

	d := startDaemon(t, proj, "github.com/acme/progress-demo")
	appSock := filepath.Join(t.TempDir(), "app.sock")
	appLn, err := ipc.Listen(appSock)
	if err != nil {
		t.Fatal(err)
	}
	defer appLn.Close()

	var (
		hintMu sync.Mutex
		hints  []map[string]any
	)
	go func() {
		for {
			c, err := appLn.Accept()
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.NewDecoder(c).Decode(&m)
			_, _ = c.Write([]byte("{\"ok\":true}\n"))
			_ = c.Close()
			if m["op"] == "link_hint" {
				hintMu.Lock()
				hints = append(hints, m)
				hintMu.Unlock()
			}
		}
	}()
	d.svc.SetAppSocketPath(func() string { return appSock })

	inv := srv.addInvite("prog@example.com", "Prog")
	d.callOK(t, map[string]any{
		"op":          "join",
		"invite_code": inv,
		"device_name": "desk",
		"server_url":  srv.URL(),
	})
	d.callOK(t, map[string]any{"op": "sync_attach", "project_id": proj.ID})

	// Pause blob uploads until the test observes live syncing status via IPC.
	uploadStarted := make(chan struct{})
	releaseUploads := make(chan struct{})
	var startOnce sync.Once
	var failUploads atomic.Bool
	srv.mu.Lock()
	srv.onBlobPut = func(_ *http.Request, _ string) (int, string) {
		if failUploads.Load() {
			return http.StatusInternalServerError, "injected blob failure"
		}
		startOnce.Do(func() { close(uploadStarted) })
		<-releaseUploads
		return 0, ""
	}
	srv.mu.Unlock()

	syncDone := make(chan map[string]any, 1)
	go func() {
		syncDone <- d.callOK(t, map[string]any{"op": "sync_run", "project_id": proj.ID})
	}()

	select {
	case <-uploadStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for blob upload to start")
	}

	// Verify live progress is visible in both daemon status and sync_status, and duplicate sync_run is rejected.
	stResp := d.callOK(t, map[string]any{"op": "status"})
	statusMap := stResp["status"].(map[string]any)
	spMap, ok := statusMap["syncProgress"].(map[string]any)
	if !ok || spMap[proj.ID] == nil {
		t.Fatalf("expected active syncProgress in status, got %+v", statusMap)
	}
	ssResp := d.callOK(t, map[string]any{"op": "sync_status", "project_id": proj.ID})
	syncView := ssResp["sync"].(map[string]any)
	if syncView["syncing"] != true || syncView["progress"] == nil {
		t.Fatalf("expected syncing=true with progress in sync_status, got %+v", syncView)
	}
	var dupResp map[string]any
	_ = json.Unmarshal(d.callRaw(t, map[string]any{"op": "sync_run", "project_id": proj.ID}), &dupResp)
	if dupResp["ok"] != false {
		t.Fatalf("expected overlapping sync_run to fail, got %+v", dupResp)
	}

	close(releaseUploads)
	select {
	case <-syncDone:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for sync_run to complete")
	}

	waitUntil(t, 2*time.Second, "terminal done sync_progress hint", func() bool {
		hintMu.Lock()
		defer hintMu.Unlock()
		for _, h := range hints {
			if h["kind"] == "sync_progress" && h["phase"] == "done" && h["project_id"] == proj.ID && h["project_name"] == proj.Name {
				return true
			}
		}
		return false
	})

	ssAfter := d.callOK(t, map[string]any{"op": "sync_status", "project_id": proj.ID})["sync"].(map[string]any)
	if ssAfter["syncing"] != false || ssAfter["progress"] != nil {
		t.Fatalf("expected syncing=false after completion, got %+v", ssAfter)
	}

	// Trigger a failed sync and verify syncing clears cleanly and error hint is delivered.
	writeRel(t, proj.Path, "biblio/books/demo/new.md", []byte("causes error\n"))
	failUploads.Store(true)
	var errResp map[string]any
	_ = json.Unmarshal(d.callRaw(t, map[string]any{"op": "sync_run", "project_id": proj.ID}), &errResp)
	if errResp["ok"] != false {
		t.Fatalf("expected injected upload failure, got %+v", errResp)
	}
	ssErr := d.callOK(t, map[string]any{"op": "sync_status", "project_id": proj.ID})["sync"].(map[string]any)
	if ssErr["syncing"] != false || ssErr["lastError"] == "" {
		t.Fatalf("expected syncing=false and lastError set after error, got %+v", ssErr)
	}
	waitUntil(t, 2*time.Second, "terminal error sync_progress hint", func() bool {
		hintMu.Lock()
		defer hintMu.Unlock()
		for _, h := range hints {
			if h["kind"] == "sync_progress" && h["phase"] == "error" && h["project_id"] == proj.ID && h["error"] != "" {
				return true
			}
		}
		return false
	})
}

func TestLinkDaemonSendAppHintAckLoggingAndDeadSocket(t *testing.T) {
	home := t.TempDir()
	svc, err := NewService(
		filepath.Join(home, "link.json"),
		filepath.Join(home, "link-state.json"),
		func() ([]project.Project, error) { return nil, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	svc.SetHintTimeout(150 * time.Millisecond)

	var (
		logMu sync.Mutex
		logs  []string
	)
	svc.SetHintLogger(func(format string, args ...any) {
		logMu.Lock()
		logs = append(logs, fmt.Sprintf(format, args...))
		logMu.Unlock()
	})

	// 1. Dead socket logs error and never blocks caller even when flooded past maxHintQueue.
	deadSock := filepath.Join(t.TempDir(), "missing.sock")
	svc.SetAppSocketPath(func() string { return deadSock })
	start := time.Now()
	for i := range maxHintQueue + 20 {
		svc.sendAppHint(map[string]any{"op": "link_hint", "kind": "sync_progress", "project_id": "p1", "phase": "uploading", "done": i, "total": 100})
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Fatalf("sendAppHint blocked caller on dead socket: %v", time.Since(start))
	}
	waitUntil(t, 2*time.Second, "dead socket error logged", func() bool {
		logMu.Lock()
		defer logMu.Unlock()
		for _, l := range logs {
			if strings.Contains(l, "dial") {
				return true
			}
		}
		return false
	})

	// 2. Responsive socket receiving FIFO hints and rejecting one logs rejection while acking others cleanly.
	appSock := filepath.Join(t.TempDir(), "app.sock")
	ln, err := ipc.Listen(appSock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	received := make(chan map[string]any, 8)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			var m map[string]any
			_ = json.NewDecoder(c).Decode(&m)
			if m["kind"] == "reject_me" {
				_, _ = c.Write([]byte("{\"ok\":false,\"error\":\"nope\"}\n"))
			} else {
				_, _ = c.Write([]byte("{\"ok\":true}\n"))
			}
			_ = c.Close()
			received <- m
		}
	}()
	svc.SetAppSocketPath(func() string { return appSock })

	svc.sendAppHint(map[string]any{"op": "link_hint", "kind": "mail", "project_id": "p1", "project_name": "Alpha", "mail_id": "m1"})
	svc.sendAppHint(map[string]any{"op": "link_hint", "kind": "reject_me"})

	first := <-received
	second := <-received
	if first["kind"] != "mail" || first["project_name"] != "Alpha" || second["kind"] != "reject_me" {
		t.Fatalf("unexpected FIFO delivery: first=%+v second=%+v", first, second)
	}
	waitUntil(t, 2*time.Second, "rejected ack logged", func() bool {
		logMu.Lock()
		defer logMu.Unlock()
		for _, l := range logs {
			if strings.Contains(l, "rejected") && strings.Contains(l, "nope") {
				return true
			}
		}
		return false
	})
}

func TestLinkDaemonDeviceDelete(t *testing.T) {
	srv := newFakeLinkServer()
	defer srv.Close()

	proj := project.Project{ID: "p-del", Name: "Del", Path: t.TempDir()}
	d1 := startDaemon(t, proj, "github.com/acme/del")
	d2 := startDaemon(t, proj, "github.com/acme/del")

	inv := srv.addInvite("del@example.com", "Del")
	st1 := d1.callOK(t, map[string]any{
		"op":          "join",
		"invite_code": inv,
		"device_name": "desk",
		"server_url":  srv.URL(),
	})["status"].(map[string]any)
	accID := st1["accountId"].(string)

	reqResp := d2.callOK(t, map[string]any{
		"op":          "device_request",
		"account_id":  accID,
		"device_name": "laptop",
		"server_url":  srv.URL(),
	})
	code := reqResp["pending"].(map[string]any)["code"].(string)
	dev2 := d1.callOK(t, map[string]any{"op": "device_approve", "code": code})["device"].(map[string]any)
	dev2ID := dev2["id"].(string)

	// Invalid ID fails locally.
	var badResp map[string]any
	_ = json.Unmarshal(d1.callRaw(t, map[string]any{"op": "device_delete", "device_id": "bad"}), &badResp)
	if badResp["ok"] != false {
		t.Fatalf("expected invalid device_id error, got %+v", badResp)
	}

	// Active device cannot be deleted (409 from server).
	var activeResp map[string]any
	_ = json.Unmarshal(d1.callRaw(t, map[string]any{"op": "device_delete", "device_id": dev2ID}), &activeResp)
	if activeResp["ok"] != false || !strings.Contains(fmt.Sprint(activeResp["error"]), "409") {
		t.Fatalf("expected 409 for active device delete, got %+v", activeResp)
	}

	// Revoke then delete succeeds and removes device from devices_list.
	d1.callOK(t, map[string]any{"op": "device_revoke", "device_id": dev2ID})
	d1.callOK(t, map[string]any{"op": "device_delete", "device_id": dev2ID})

	listResp := d1.callOK(t, map[string]any{"op": "devices_list"})
	devs := listResp["devices"].([]any)
	if len(devs) != 1 {
		t.Fatalf("expected 1 device left after delete, got %d (%+v)", len(devs), devs)
	}

	// Deleting again returns 404.
	var goneResp map[string]any
	_ = json.Unmarshal(d1.callRaw(t, map[string]any{"op": "device_delete", "device_id": dev2ID}), &goneResp)
	if goneResp["ok"] != false || !strings.Contains(fmt.Sprint(goneResp["error"]), "404") {
		t.Fatalf("expected 404 on second delete, got %+v", goneResp)
	}
}
