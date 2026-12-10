// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package mailboxsvc runs the mailbox daemon: it keeps the tunnel matching mailbox.json,
// runs the local post office, and answers the app's calls on mailbox.sock.
package mailboxsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/mailboxhttp"
	"github.com/faizalv/lemongrass/internal/project"
	"github.com/faizalv/lemongrass/internal/tunnel"
)

const (
	connectTimeout = 30 * time.Second
	hintTimeout    = 300 * time.Millisecond
)

func SocketPath() string {
	return ipc.Address("mailbox")
}

type request struct {
	Op        string `json:"op"`
	ProjectID string `json:"project_id,omitempty"`
	DraftID   string `json:"draft_id,omitempty"`
	GrantID   string `json:"grant_id,omitempty"`
	MailID    string `json:"mail_id,omitempty"`
	Part      string `json:"part,omitempty"`
}

// Status is what the app shows; it holds no tokens or secrets.
type Status struct {
	Running         bool                           `json:"running"`
	Connecting      bool                           `json:"connecting"`
	URL             string                         `json:"url,omitempty"`
	Until           time.Time                      `json:"until,omitzero"`
	Error           string                         `json:"error,omitempty"`
	LastUsed        map[string]time.Time           `json:"lastUsed"`
	Postcodes       []mailbox.LocalPostcode        `json:"postcodes"`
	Notices         []mailbox.AddressNotice        `json:"notices"`
	ReaderStats     map[string]mailbox.ReaderStats `json:"readerStats"`
	UnreadCount     int                            `json:"unreadCount"`
	UnreadByProject map[string]int                 `json:"unreadByProject"`
}

type response struct {
	OK         bool                         `json:"ok"`
	Error      string                       `json:"error,omitempty"`
	Status     *Status                      `json:"status,omitempty"`
	Drafts     []mailbox.DraftSummary       `json:"drafts,omitempty"`
	Mail       *mailbox.SentLetterSummary   `json:"mail,omitempty"`
	Letters    []mailbox.InboxLetterSummary `json:"letters,omitempty"`
	Sent       []mailbox.SentLetterSummary  `json:"sent,omitempty"`
	Kind       string                       `json:"kind,omitempty"`
	MediaType  string                       `json:"mediaType,omitempty"`
	Text       string                       `json:"text,omitempty"`
	DataBase64 string                       `json:"dataBase64,omitempty"`
}

// ProviderFunc builds the tunnel provider for a config; the returned key changes whenever the tunnel must be reopened.
type ProviderFunc func(mailbox.Tunnel) (tunnel.Provider, string)

type Service struct {
	store       *mailbox.Store
	po          *mailbox.PostOffice
	handler     http.Handler
	provider    ProviderFunc
	projects    func() ([]project.Project, error)
	appSockPath func() string
	now         func() time.Time

	mu        sync.Mutex
	running   *run
	failedKey string
	// heldKey is the tunnel mailbox.json already asked for when the daemon started, which it never opens.
	heldKey    string
	connecting bool
	lastErr    string
	lastUsed   map[string]time.Time
}

type run struct {
	key    string
	until  time.Time
	url    string
	srv    *http.Server
	cancel context.CancelFunc
}

func NewService(store *mailbox.Store, po *mailbox.PostOffice, provider ProviderFunc, projectsFn func() ([]project.Project, error)) *Service {
	if projectsFn == nil {
		projectsFn = project.List
	}
	s := &Service{
		store:       store,
		po:          po,
		provider:    provider,
		projects:    projectsFn,
		appSockPath: func() string { return ipc.Address("app") },
		now:         time.Now,
		lastUsed:    map[string]time.Time{},
	}
	h := mailboxhttp.NewServer(store, po)
	h.OnUse = s.used
	s.handler = h
	po.OnReply = func(projectID, mailID string) {
		s.sendAppHint(map[string]string{
			"op":         "mailbox_hint",
			"kind":       "reply",
			"project_id": projectID,
			"mail_id":    mailID,
		})
	}
	po.OnManyAddress = func(grantID string, _ int) {
		s.sendAppHint(map[string]string{
			"op":       "mailbox_hint",
			"kind":     "many_addresses",
			"grant_id": grantID,
		})
	}
	return s
}

func (s *Service) SetAppSocketPath(fn func() string) {
	s.appSockPath = fn
}

func (s *Service) used(grantID string, at time.Time) {
	s.mu.Lock()
	s.lastUsed[grantID] = at
	s.mu.Unlock()
}

func (s *Service) sendAppHint(payload map[string]string) {
	if s.appSockPath == nil {
		return
	}
	sock := s.appSockPath()
	if sock == "" {
		return
	}
	go func() {
		conn, err := ipc.Dial(sock, hintTimeout)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(hintTimeout))
		_ = json.NewEncoder(conn).Encode(payload)
	}()
}

// Sync opens, reopens or closes the tunnel so it matches mailbox.json and the clock.
func (s *Service) Sync() {
	cfg, err := s.store.Config()
	if err != nil {
		s.mu.Lock()
		s.lastErr = err.Error()
		s.mu.Unlock()
		return
	}
	_ = s.po.ReconcileConfig(cfg)
	t := cfg.Tunnel
	want := t.Until.After(s.now())
	provider, key := s.tunnelKey(t)

	s.mu.Lock()
	var old *run
	if s.running != nil && (!want || s.running.key != key) {
		old, s.running = s.running, nil
	}
	if !want {
		s.failedKey, s.heldKey, s.lastErr = "", "", ""
	}
	start := want && s.running == nil && s.failedKey != key && s.heldKey != key
	s.connecting = start
	s.mu.Unlock()
	shutdown(old)
	if !start {
		return
	}

	ln, url, cancel, err := listen(provider)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.connecting = false
	if err != nil {
		s.failedKey, s.lastErr = key, err.Error()
		log.Printf("mailboxsvc: tunnel not opened: %v", err)
		return
	}
	if s.running != nil {
		ln.Close()
		cancel()
		return
	}
	srv := mailboxhttp.NewHTTPServer(s.handler)
	s.running = &run{key: key, until: t.Until, url: url, srv: srv, cancel: cancel}
	s.failedKey, s.lastErr = "", ""
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("mailboxsvc: serving: %v", err)
		}
	}()
	log.Printf("mailboxsvc: tunnel open at %s until %s", url, t.Until.Format(time.RFC3339))
}

func (s *Service) tunnelKey(t mailbox.Tunnel) (tunnel.Provider, string) {
	provider, key := s.provider(t)
	return provider, fmt.Sprintf("%s|%d", key, t.Until.UnixNano())
}

// holdLeftover keeps a tunnel that mailbox.json still asks for at start closed, so a reboot or a
// daemon restart never reopens one; only an open written while the daemon runs changes the key.
func (s *Service) holdLeftover() {
	cfg, err := s.store.Config()
	if err != nil || !cfg.Tunnel.Until.After(s.now()) {
		return
	}
	_, key := s.tunnelKey(cfg.Tunnel)
	s.mu.Lock()
	s.heldKey = key
	s.mu.Unlock()
}

func listen(p tunnel.Provider) (net.Listener, string, context.CancelFunc, error) {
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		ln  net.Listener
		url string
		err error
	}
	done := make(chan result, 1)
	go func() {
		ln, url, err := p.Listen(ctx)
		done <- result{ln, url, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			cancel()
			return nil, "", nil, r.err
		}
		return r.ln, r.url, cancel, nil
	case <-time.After(connectTimeout):
		cancel()
		go func() {
			if r := <-done; r.ln != nil {
				r.ln.Close()
			}
		}()
		return nil, "", nil, errors.New("mailboxsvc: the tunnel did not connect in time")
	}
}

func shutdown(r *run) {
	if r == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = r.srv.Shutdown(ctx)
	r.cancel()
	log.Printf("mailboxsvc: tunnel closed")
}

// Stop closes the tunnel, if open, without touching mailbox.json.
func (s *Service) Stop() {
	s.mu.Lock()
	r := s.running
	s.running = nil
	s.mu.Unlock()
	shutdown(r)
}

func (s *Service) Status() Status {
	cfg, _ := s.store.Config()
	unreadTotal, unreadByProj := s.po.UnreadSummary()
	postcodes := s.po.LocalPostcodes(cfg)
	if postcodes == nil {
		postcodes = []mailbox.LocalPostcode{}
	}
	notices := s.po.Notices()
	stats := s.po.ReaderStatsMap()

	s.mu.Lock()
	defer s.mu.Unlock()
	st := Status{
		Error:           s.lastErr,
		LastUsed:        map[string]time.Time{},
		Postcodes:       postcodes,
		Notices:         notices,
		ReaderStats:     stats,
		UnreadCount:     unreadTotal,
		UnreadByProject: unreadByProj,
	}
	for id, at := range s.lastUsed {
		st.LastUsed[id] = at
	}
	st.Connecting = s.connecting
	if s.running != nil {
		st.Running, st.URL, st.Until = true, s.running.url, s.running.until
	}
	return st
}

// Run syncs on every tick, which is what closes the tunnel when its time is up.
func (s *Service) Run(ctx context.Context, every time.Duration) {
	s.holdLeftover()
	s.Sync()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.Stop()
			return
		case <-t.C:
			s.Sync()
		}
	}
}

// Serve answers mailbox.sock.
func (s *Service) Serve(l net.Listener) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return err
		}
		go s.handleConn(conn)
	}
}

func (s *Service) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(s.now().Add(connectTimeout + 5*time.Second))
	var req request
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		_ = json.NewEncoder(conn).Encode(response{Error: "mailboxsvc: " + err.Error()})
		return
	}
	switch req.Op {
	case "reload":
		s.store.Reload()
		s.mu.Lock()
		s.failedKey = ""
		s.mu.Unlock()
		s.Sync()
		st := s.Status()
		_ = json.NewEncoder(conn).Encode(response{OK: true, Status: &st})
	case "status":
		st := s.Status()
		_ = json.NewEncoder(conn).Encode(response{OK: true, Status: &st})
	case "dismiss_notice":
		if err := s.po.DismissNotice(req.GrantID); err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(response{OK: true})
	case "list_drafts":
		projs, err := s.filterProjects(req.ProjectID)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		drafts := mailbox.ListDrafts(projs)
		_ = json.NewEncoder(conn).Encode(response{OK: true, Drafts: drafts})
	case "send_local":
		mail, err := s.handleSendLocal(req)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(response{OK: true, Mail: &mail})
	case "list_inbox":
		projs, err := s.filterProjects(req.ProjectID)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		letters := mailbox.ListInbox(projs, s.po.IsLocalUnread)
		_ = json.NewEncoder(conn).Encode(response{OK: true, Letters: letters})
	case "read_inbox_part":
		proj, err := s.findProject(req.ProjectID)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		part, err := mailbox.ReadInboxPart(proj.Path, req.MailID, req.Part)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(response{
			OK:         true,
			Kind:       part.Kind,
			MediaType:  part.MediaType,
			Text:       part.Text,
			DataBase64: part.DataBase64,
		})
	case "mark_inbox_read":
		if err := s.po.MarkLocalRead(req.ProjectID, req.MailID); err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		_ = json.NewEncoder(conn).Encode(response{OK: true})
	case "list_sent":
		projs, err := s.filterProjects(req.ProjectID)
		if err != nil {
			_ = json.NewEncoder(conn).Encode(response{Error: err.Error()})
			return
		}
		sent := mailbox.ListSent(projs, s.po.SentOverlay, s.po.IsLocalUnread)
		// Matches our IPC contract where list_sent responds with {"ok": true, "letters": [...]}.
		_ = json.NewEncoder(conn).Encode(struct {
			OK      bool                        `json:"ok"`
			Letters []mailbox.SentLetterSummary `json:"letters"`
		}{OK: true, Letters: sent})
	default:
		_ = json.NewEncoder(conn).Encode(response{Error: "mailboxsvc: unknown op " + req.Op})
	}
}

func (s *Service) filterProjects(projectID string) ([]project.Project, error) {
	all, err := s.projects()
	if err != nil {
		return nil, fmt.Errorf("mailboxsvc: listing projects: %w", err)
	}
	if projectID == "" {
		return all, nil
	}
	for _, p := range all {
		if p.ID == projectID {
			return []project.Project{p}, nil
		}
	}
	return nil, fmt.Errorf("mailboxsvc: unknown project %q", projectID)
}

func (s *Service) findProject(projectID string) (project.Project, error) {
	if projectID == "" {
		return project.Project{}, errors.New("mailboxsvc: project_id is required")
	}
	projs, err := s.filterProjects(projectID)
	if err != nil {
		return project.Project{}, err
	}
	return projs[0], nil
}

func (s *Service) handleSendLocal(req request) (mailbox.SentLetterSummary, error) {
	if req.ProjectID == "" || req.DraftID == "" || req.GrantID == "" {
		return mailbox.SentLetterSummary{}, errors.New("mailboxsvc: project_id, draft_id, and grant_id are required")
	}
	proj, err := s.findProject(req.ProjectID)
	if err != nil {
		return mailbox.SentLetterSummary{}, err
	}
	cfg, err := s.store.Config()
	if err != nil {
		return mailbox.SentLetterSummary{}, err
	}
	var grant mailbox.Grant
	found := false
	for _, g := range cfg.Grants {
		if g.ID == req.GrantID {
			grant, found = g, true
			break
		}
	}
	if !found {
		return mailbox.SentLetterSummary{}, fmt.Errorf("mailboxsvc: unknown reader grant %q", req.GrantID)
	}
	rec, err := s.po.QueueLetter(cfg, proj, req.DraftID, grant)
	if err != nil {
		return mailbox.SentLetterSummary{}, err
	}
	parts := make([]mailbox.PartView, len(rec.Manifest.Parts))
	for i, pt := range rec.Manifest.Parts {
		parts[i] = mailbox.PartView{
			Name:      pt.Name,
			Kind:      pt.Kind,
			MediaType: pt.MediaType,
			Summary:   pt.Summary,
			Size:      pt.Size,
		}
	}
	return mailbox.SentLetterSummary{
		ProjectID:    proj.ID,
		MailID:       rec.MailID,
		Transport:    rec.Transport,
		FromPostcode: rec.FromPostcode,
		ToType:       rec.ToType,
		ToID:         rec.ToID,
		ToLabel:      rec.ToLabel,
		ToGrant:      rec.ToGrant,
		InReplyTo:    rec.InReplyTo,
		SentAt:       rec.SentAt,
		Title:        rec.Manifest.Title,
		Type:         rec.Manifest.Type,
		Intent:       rec.Manifest.Intent,
		Parts:        parts,
		Replies:      []mailbox.InboxLetterSummary{},
	}, nil
}

// DefaultProvider maps mailbox.json's tunnel section to ngrok or the local listener, with NGROK_AUTHTOKEN as the authtoken fallback.
func DefaultProvider(clientVersion string) ProviderFunc {
	return func(t mailbox.Tunnel) (tunnel.Provider, string) {
		if t.Provider == "local" {
			return tunnel.Local{Port: t.LocalPort}, fmt.Sprintf("local|%d", t.LocalPort)
		}
		token := t.Authtoken
		if token == "" {
			token = os.Getenv("NGROK_AUTHTOKEN")
		}
		key := "ngrok|" + mailbox.HashToken(token) + "|" + t.Domain
		return tunnel.Ngrok{Authtoken: token, Domain: t.Domain, ClientName: "lgrass-mailbox", Version: clientVersion}, key
	}
}
