// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailboxsvc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/project"
	"github.com/faizalv/lemongrass/internal/tunnel"
)

type loopback struct{ fail bool }

func (p loopback) Listen(ctx context.Context) (net.Listener, string, error) {
	if p.fail {
		return nil, "", errors.New("tunnel: refused")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, "", err
	}
	return ln, "http://" + ln.Addr().String(), nil
}

func setup(t *testing.T, until time.Time, provider string) (*Service, string, string, project.Project) {
	t.Helper()
	home := t.TempDir()
	projDir := t.TempDir()
	proj := project.Project{ID: "p1", Name: "sample-app", Path: projDir}
	token, hash, _ := mailbox.MintToken()
	path := filepath.Join(home, "mailbox.json")
	writeConfig(t, path, mailbox.Config{
		Projects: []mailbox.ProjectAlias{{Alias: "sample-app", ProjectID: proj.ID}},
		Grants:   []mailbox.Grant{{ID: "g1", Label: "Alice", TokenHash: hash, ExpiresAt: time.Now().Add(time.Hour)}},
		Tunnel:   mailbox.Tunnel{Provider: provider, Until: until},
	})
	projectsFn := func() ([]project.Project, error) { return []project.Project{proj}, nil }
	po, err := mailbox.NewPostOffice(filepath.Join(home, "mailbox-state.json"), filepath.Join(home, "mailbox-blobs"), projectsFn)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(mailbox.NewStore(path), po, func(tn mailbox.Tunnel) (tunnel.Provider, string) {
		return loopback{fail: tn.Provider == "broken"}, tn.Provider
	}, projectsFn)
	svc.SetAppSocketPath(func() string { return "" })
	t.Cleanup(svc.Stop)
	return svc, path, token, proj
}

func writeConfig(t *testing.T, path string, cfg mailbox.Config) {
	t.Helper()
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Duration(len(data)) * time.Millisecond)
	os.Chtimes(path, later, later)
}

func TestTunnelFollowsConfigAndServesMCPWithAuth(t *testing.T) {
	until := time.Now().Add(time.Hour).Truncate(time.Second)
	svc, path, token, _ := setup(t, until, "fake")
	svc.Sync()
	st := svc.Status()
	if !st.Running || st.URL == "" || !st.Until.Equal(until) {
		t.Fatalf("status after open: %+v", st)
	}
	req, _ := http.NewRequest("POST", st.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("mcp through tunnel: %d", resp.StatusCode)
	}
	if _, ok := svc.Status().LastUsed["g1"]; !ok {
		t.Errorf("last used not recorded")
	}

	writeConfig(t, path, mailbox.Config{Tunnel: mailbox.Tunnel{Provider: "fake", Until: time.Now().Add(-time.Minute)}})
	svc.Sync()
	if svc.Status().Running {
		t.Errorf("tunnel still open after its time ran out")
	}
	if _, err := http.Post(st.URL+"/mcp", "application/json", strings.NewReader(`{}`)); err == nil {
		t.Errorf("closed tunnel still answers")
	}
}

func TestExpiryClosesWithoutAConfigChange(t *testing.T) {
	svc, _, _, _ := setup(t, time.Now().Add(time.Hour), "fake")
	svc.Sync()
	svc.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	svc.Sync()
	if svc.Status().Running {
		t.Errorf("tunnel open past its until")
	}
}

func TestFailedOpenIsReportedAndNotRetriedUntilReload(t *testing.T) {
	svc, _, _, _ := setup(t, time.Now().Add(time.Hour), "broken")
	svc.Sync()
	st := svc.Status()
	if st.Running || st.Error == "" {
		t.Fatalf("status after a failed open: %+v", st)
	}
	if svc.failedKey == "" {
		t.Errorf("failure not remembered")
	}
}

func TestLeftoverTunnelStaysClosedAtStart(t *testing.T) {
	svc, path, _, _ := setup(t, time.Now().Add(time.Hour), "fake")
	svc.holdLeftover()
	svc.Sync()
	if svc.Status().Running {
		t.Fatal("a tunnel left open in mailbox.json reopened at start")
	}
	writeConfig(t, path, mailbox.Config{Tunnel: mailbox.Tunnel{Provider: "fake", Until: time.Now().Add(2 * time.Hour)}})
	svc.Sync()
	if !svc.Status().Running {
		t.Fatal("an open written after start did not open")
	}
	writeConfig(t, path, mailbox.Config{Tunnel: mailbox.Tunnel{Provider: "fake"}})
	svc.Sync()
	if svc.Status().Running {
		t.Error("tunnel still open after close")
	}
}

func TestSocketOpsAndDraftSendFlow(t *testing.T) {
	svc, _, _, proj := setup(t, time.Now().Add(time.Hour), "fake")
	sock := filepath.Join(t.TempDir(), "mailbox.sock")
	l, err := ipc.Listen(sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go svc.Serve(l)

	call := func(req request, out any) {
		t.Helper()
		conn, err := ipc.Dial(sock, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if err := json.NewEncoder(conn).Encode(req); err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(conn).Decode(out); err != nil {
			t.Fatal(err)
		}
	}

	// reload + status
	for _, op := range []string{"reload", "status"} {
		var resp response
		call(request{Op: op}, &resp)
		if !resp.OK || resp.Status == nil || !resp.Status.Running {
			t.Fatalf("%s: %+v", op, resp)
		}
	}

	// Create draft, list_drafts, send_local, list_sent.
	draftDir := filepath.Join(proj.Path, "biblio/mailbox/out/draft-1")
	os.MkdirAll(draftDir, 0o755)
	os.WriteFile(filepath.Join(draftDir, "note.md"), []byte("Hello"), 0o644)
	dm, _ := json.Marshal(mailbox.DraftManifest{
		V:      1,
		Title:  "Draft one",
		Intent: "Test IPC send.",
		Parts:  []mailbox.DraftPart{{Name: "note.md", Summary: "Short note"}},
	})
	os.WriteFile(filepath.Join(draftDir, "manifest.json"), dm, 0o644)

	var draftsResp response
	call(request{Op: "list_drafts", ProjectID: proj.ID}, &draftsResp)
	if !draftsResp.OK || len(draftsResp.Drafts) != 1 || !draftsResp.Drafts[0].Valid {
		t.Fatalf("list_drafts: %+v", draftsResp)
	}

	var sendResp response
	call(request{Op: "send_local", ProjectID: proj.ID, DraftID: "draft-1", GrantID: "g1"}, &sendResp)
	if !sendResp.OK || sendResp.Mail == nil || sendResp.Mail.Title != "Draft one" {
		t.Fatalf("send_local: %+v", sendResp)
	}

	var sentResp struct {
		OK      bool                        `json:"ok"`
		Letters []mailbox.SentLetterSummary `json:"letters"`
	}
	call(request{Op: "list_sent", ProjectID: proj.ID}, &sentResp)
	if !sentResp.OK || len(sentResp.Letters) != 1 || sentResp.Letters[0].MailID != sendResp.Mail.MailID {
		t.Fatalf("list_sent: %+v", sentResp)
	}
}
