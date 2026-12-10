// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailboxhttp

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/project"
)

type testEnv struct {
	srv     *Server
	po      *mailbox.PostOffice
	token   string
	cfg     mailbox.Config
	proj    project.Project
	cfgPath string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	home := t.TempDir()
	projDir := t.TempDir()
	proj := project.Project{ID: "p1", Name: "demo-project", Path: projDir}
	token, hash, err := mailbox.MintToken()
	if err != nil {
		t.Fatal(err)
	}
	cfg := mailbox.Config{
		Projects: []mailbox.ProjectAlias{{Alias: "demo-project", ProjectID: proj.ID}},
		Grants: []mailbox.Grant{{
			ID:        "g1",
			Label:     "Reader",
			ExpiresAt: time.Now().Add(time.Hour),
			CreatedAt: time.Now(),
			TokenHash: hash,
		}},
	}
	cfgPath := filepath.Join(home, "mailbox.json")
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(cfgPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	po, err := mailbox.NewPostOffice(
		filepath.Join(home, "mailbox-state.json"),
		filepath.Join(home, "mailbox-blobs"),
		func() ([]project.Project, error) { return []project.Project{proj}, nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(mailbox.NewStore(cfgPath), po)
	return &testEnv{srv: srv, po: po, token: token, cfg: cfg, proj: proj, cfgPath: cfgPath}
}

func (e *testEnv) mcpCall(t *testing.T, body string, headers ...[2]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+e.token)
	req.Header.Set("Content-Type", "application/json")
	for _, h := range headers {
		req.Header.Set(h[0], h[1])
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	return rec
}

func TestHTTPMethodsBodyLimitAndAuth(t *testing.T) {
	e := newTestEnv(t)

	// GET /read is removed (404).
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/read", nil)
	req.Header.Set("Authorization", "Bearer "+e.token)
	e.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("GET /read: got %d, want 404", rec.Code)
	}

	// GET /mcp -> 405 with Allow: POST.
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mcp", nil)
	e.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("GET /mcp: code=%d allow=%q", rec.Code, rec.Header().Get("Allow"))
	}

	// Body > 64 KiB -> 413.
	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":"` + strings.Repeat("a", maxBodyBytes+10) + `"}`
	rec = e.mcpCall(t, big)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body: got %d, want 413", rec.Code)
	}

	// Failure limiter locks out after 30 bad tokens.
	for i := range maxFailures {
		r := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		r.Header.Set("Authorization", "Bearer lgn_invalid")
		w := httptest.NewRecorder()
		e.srv.ServeHTTP(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("bad token #%d: got %d, want 401", i+1, w.Code)
		}
	}
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 lockout, got %d", rec.Code)
	}
}

func TestMCPInitializeToolsAndFullReaderFlow(t *testing.T) {
	e := newTestEnv(t)

	// Initialize reports lgrass-mailbox v1 and exact instructions.
	rec := e.mcpCall(t, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2099-01-01"}}`)
	if rec.Code != 200 {
		t.Fatalf("initialize status %d", rec.Code)
	}
	var initResp struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"serverInfo"`
			Instructions string `json:"instructions"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &initResp); err != nil {
		t.Fatal(err)
	}
	if initResp.Result.ProtocolVersion != "2025-11-25" || initResp.Result.ServerInfo.Name != "lgrass-mailbox" || initResp.Result.ServerInfo.Version != "1" {
		t.Fatalf("unexpected initialize: %+v", initResp.Result)
	}
	if initResp.Result.Instructions != instructions {
		t.Fatalf("instructions mismatch: %q", initResp.Result.Instructions)
	}

	// Notification gets 202.
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("notification: got %d, want 202", rec.Code)
	}

	// Batch gets -32600.
	rec = e.mcpCall(t, `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`)
	if !strings.Contains(rec.Body.String(), "-32600") {
		t.Fatalf("expected -32600 on batch, got %s", rec.Body.String())
	}

	// tools/list returns the 4 standard tools.
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var listResp struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatal(err)
	}
	if len(listResp.Result.Tools) != 4 {
		t.Fatalf("expected 4 tools, got %+v", listResp.Result.Tools)
	}

	// Queue a draft letter and walk through read, mark, write over MCP.
	draftDir := filepath.Join(e.proj.Path, "biblio/mailbox/out/d1")
	if err := os.MkdirAll(draftDir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(draftDir, "notes.md"), []byte("Hello from owner"), 0o644)
	dm, _ := json.Marshal(mailbox.DraftManifest{
		V:      1,
		Title:  "Hello letter",
		Intent: "Test MCP flow.",
		Parts:  []mailbox.DraftPart{{Name: "notes.md", Summary: "Main notes"}},
	})
	os.WriteFile(filepath.Join(draftDir, "manifest.json"), dm, 0o644)
	sent, err := e.po.QueueLetter(e.cfg, e.proj, "d1", e.cfg.Grants[0])
	if err != nil {
		t.Fatal(err)
	}

	// Call postcodes.
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"postcodes","arguments":{}}}`)
	if !strings.Contains(rec.Body.String(), sent.FromPostcode) {
		t.Fatalf("postcodes response missing postcode: %s", rec.Body.String())
	}

	// Call read (part).
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"read","arguments":{"path":"`+sent.MailID+`/notes.md"}}}`)
	if !strings.Contains(rec.Body.String(), "Hello from owner") {
		t.Fatalf("read part response: %s", rec.Body.String())
	}

	// Call mark with missing parts/all -> JSON-RPC -32602.
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"mark","arguments":{"mail_id":"`+sent.MailID+`"}}}`)
	if !strings.Contains(rec.Body.String(), "-32602") {
		t.Fatalf("expected -32602, got %s", rec.Body.String())
	}

	// Call write reply.
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"write","arguments":{"postcode":"`+sent.FromPostcode+`","text":"Received, thanks!","in_reply_to":"`+sent.MailID+`"}}}`)
	if !strings.Contains(rec.Body.String(), "Sent to postcode") {
		t.Fatalf("write response: %s", rec.Body.String())
	}

	// Call mark all -> released.
	rec = e.mcpCall(t, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"mark","arguments":{"mail_id":"`+sent.MailID+`","all":true}}}`)
	if !strings.Contains(rec.Body.String(), "done and released") {
		t.Fatalf("mark all response: %s", rec.Body.String())
	}

	// Distinct X-Forwarded-For addresses trigger many_addresses notice.
	e.po.ManyAddrLimit = 2
	e.mcpCall(t, `{"jsonrpc":"2.0","id":8,"method":"ping"}`, [2]string{"X-Forwarded-For", "198.51.100.1, 10.0.0.1"})
	e.mcpCall(t, `{"jsonrpc":"2.0","id":9,"method":"ping"}`, [2]string{"X-Forwarded-For", "198.51.100.2"})
	if len(e.po.Notices()) != 1 {
		t.Fatalf("expected many_addresses notice via XFF, got %+v", e.po.Notices())
	}
	_ = bytes.NewBuffer(nil)
}
