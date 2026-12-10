// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/linksync"
	"github.com/faizalv/lemongrass/internal/project"
)

const (
	defaultHintTimeout   = 2 * time.Second
	maxHintQueue         = 64
	syncProgressThrottle = 150 * time.Millisecond
	ipcDeadline          = 10 * time.Minute
)

func SocketPath() string {
	return ipc.Address("link")
}

// Renderer-safe IPC views (private keys and session tokens are never included).

type PendingDeviceView struct {
	ID         string    `json:"id"`
	AccountID  string    `json:"accountId,omitempty"`
	Code       string    `json:"code"`
	DeviceName string    `json:"deviceName"`
	Name       string    `json:"name"`
	CreatedAt  time.Time `json:"createdAt,omitzero"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type Status struct {
	Configured      bool                             `json:"configured"`
	ServerURL       string                           `json:"serverUrl"`
	AccountID       string                           `json:"accountId,omitempty"`
	AccountName     string                           `json:"accountName,omitempty"`
	DeviceID        string                           `json:"deviceId,omitempty"`
	DeviceName      string                           `json:"deviceName,omitempty"`
	ReaderURL       string                           `json:"readerUrl,omitempty"`
	Connected       bool                             `json:"connected"`
	Connecting      bool                             `json:"connecting"`
	LastError       string                           `json:"lastError,omitempty"`
	PendingDevice   *PendingDeviceView               `json:"pendingDevice,omitempty"`
	UnreadCount     int                              `json:"unreadCount"`
	UnreadByProject map[string]int                   `json:"unreadByProject"`
	ServedPostcodes []string                         `json:"servedPostcodes"`
	Notices         []RejectionNotice                `json:"notices"`
	SyncProgress    map[string]linksync.SyncProgress `json:"syncProgress,omitempty"`
}

type DeviceView struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	ApprovedBy string     `json:"approvedBy,omitempty"`
	RevokedAt  *time.Time `json:"revokedAt,omitempty"`
	IsCurrent  bool       `json:"isCurrent"`
}

type ContactView struct {
	Peer    string    `json:"peer"`
	Email   string    `json:"email,omitempty"`
	Name    string    `json:"name,omitempty"`
	Paired  bool      `json:"paired"`
	AddedAt time.Time `json:"addedAt"`
}

type PostcodeView struct {
	ID         string   `json:"id"`
	Label      string   `json:"label"`
	Upstream   string   `json:"upstream,omitempty"`
	SharedWith []string `json:"sharedWith"`
	ProjectID  string   `json:"projectId,omitempty"`
}

type GrantView struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	CreatedAt time.Time  `json:"createdAt"`
	ExpiresAt time.Time  `json:"expiresAt"`
	RevokedAt *time.Time `json:"revokedAt,omitempty"`
}

type ObjectView struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Origin            string    `json:"origin,omitempty"`
	Latest            int       `json:"latest"`
	CreatedAt         time.Time `json:"createdAt"`
	AttachedProjectID string    `json:"attachedProjectId,omitempty"`
}

type SyncStatusView struct {
	ProjectID    string                 `json:"projectId"`
	Origin       string                 `json:"origin,omitempty"`
	Attached     bool                   `json:"attached"`
	ObjectID     string                 `json:"objectId,omitempty"`
	ObjectName   string                 `json:"objectName,omitempty"`
	LocalBase    int                    `json:"localBase"`
	ServerLatest *int                   `json:"serverLatest,omitempty"`
	Ahead        bool                   `json:"ahead"`
	Conflicts    []linksync.Conflict    `json:"conflicts"`
	SkippedFiles []linksync.SkippedFile `json:"skippedFiles"`
	LastSyncAt   *time.Time             `json:"lastSyncAt,omitempty"`
	LastError    string                 `json:"lastError,omitempty"`
	Syncing      bool                   `json:"syncing"`
	Progress     *linksync.SyncProgress `json:"progress,omitempty"`
}

type request struct {
	Op         string `json:"op"`
	InviteCode string `json:"invite_code,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	ServerURL  string `json:"server_url,omitempty"`
	AccountID  string `json:"account_id,omitempty"`
	Code       string `json:"code,omitempty"`
	PendingID  string `json:"pending_id,omitempty"`
	DeviceID   string `json:"device_id,omitempty"`
	Email      string `json:"email,omitempty"`
	Peer       string `json:"peer,omitempty"`
	ProjectID  string `json:"project_id,omitempty"`
	PostcodeID string `json:"postcode_id,omitempty"`
	Label      string `json:"label,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
	GrantID    string `json:"grant_id,omitempty"`
	DraftID    string `json:"draft_id,omitempty"`
	ToType     string `json:"to_type,omitempty"`
	ToAccount  string `json:"to_account,omitempty"`
	ToPostcode string `json:"to_postcode,omitempty"`
	ToGrant    string `json:"to_grant,omitempty"`
	ToLabel    string `json:"to_label,omitempty"`
	MailID     string `json:"mail_id,omitempty"`
	ObjectID   string `json:"object_id,omitempty"`
	CreateName string `json:"create_name,omitempty"`
}

type Service struct {
	cfgPath   string
	statePath string
	projects  func() ([]project.Project, error)
	gitOrigin func(string) string

	hintMu       sync.Mutex
	appSockPath  func() string
	hintTimeout  time.Duration
	hintLog      func(format string, args ...any)
	hintQueue    []map[string]any
	hintDraining bool

	mu               sync.Mutex
	cfg              link.DeviceConfig
	state            deviceState
	client           *link.Client
	ws               *link.MailboxSocket
	wsCancel         context.CancelFunc
	runCtx           context.Context
	connected        bool
	connecting       bool
	lastErr          string
	servedPostcodes  []string
	postcodeProjects map[string]string
	syncProgress     map[string]linksync.SyncProgress
}

func NewService(cfgPath, statePath string, projectsFn func() ([]project.Project, error)) (*Service, error) {
	if projectsFn == nil {
		projectsFn = project.List
	}
	cfg, _, err := link.LoadDeviceConfig(cfgPath)
	if err != nil {
		return nil, err
	}
	st, err := loadDeviceState(statePath)
	if err != nil {
		return nil, err
	}
	s := &Service{
		cfgPath:          cfgPath,
		statePath:        statePath,
		projects:         projectsFn,
		appSockPath:      func() string { return ipc.Address("app") },
		hintTimeout:      defaultHintTimeout,
		hintLog:          log.Printf,
		cfg:              cfg,
		state:            st,
		servedPostcodes:  []string{},
		postcodeProjects: map[string]string{},
		syncProgress:     map[string]linksync.SyncProgress{},
	}
	if cfg.Configured() {
		s.initClientLocked(cfg)
	}
	return s, nil
}

func (s *Service) SetAppSocketPath(fn func() string) {
	s.hintMu.Lock()
	s.appSockPath = fn
	s.hintMu.Unlock()
}

func (s *Service) SetHintTimeout(d time.Duration) {
	s.hintMu.Lock()
	s.hintTimeout = d
	s.hintMu.Unlock()
}

func (s *Service) SetHintLogger(fn func(format string, args ...any)) {
	s.hintMu.Lock()
	s.hintLog = fn
	s.hintMu.Unlock()
}

func (s *Service) SetGitOriginFunc(fn func(string) string) {
	s.gitOrigin = fn
}

func (s *Service) initClientLocked(cfg link.DeviceConfig) {
	cl := link.NewClient(cfg.ServerURL)
	cl.SetCredentials(cfg.DeviceID, cfg.PrivateKey, cfg.SessionToken, cfg.SessionExpiresAt, func(sess link.Session) {
		s.mu.Lock()
		s.cfg.SessionToken = sess.Token
		s.cfg.SessionExpiresAt = sess.ExpiresAt
		_ = link.SaveDeviceConfig(s.cfgPath, s.cfg)
		s.mu.Unlock()
	})
	s.client = cl
}

// Run supervises the mailbox WebSocket for the lifetime of ctx.
func (s *Service) Run(ctx context.Context) {
	s.mu.Lock()
	s.runCtx = ctx
	configured := s.cfg.Configured()
	s.mu.Unlock()
	if configured {
		s.startWS()
	}
	<-ctx.Done()
	s.stopWS()
}

func (s *Service) startWS() {
	s.mu.Lock()
	if s.wsCancel != nil {
		s.wsCancel()
		s.wsCancel = nil
	}
	if !s.cfg.Configured() || s.client == nil {
		s.ws = nil
		s.connected = false
		s.connecting = false
		s.mu.Unlock()
		return
	}
	baseCtx := s.runCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	wsCtx, cancel := context.WithCancel(baseCtx)
	ms := link.NewMailboxSocket(s.client, s.cfg.AccountID)
	s.ws = ms
	s.wsCancel = cancel
	s.connecting = true
	s.mu.Unlock()

	ms.OnConnected = func() {
		s.mu.Lock()
		s.connected = true
		s.connecting = false
		s.lastErr = ""
		s.mu.Unlock()
		s.sendAppHint(map[string]any{"op": "link_hint", "kind": "status"})
		go func() {
			rctx, rcancel := context.WithTimeout(wsCtx, 30*time.Second)
			defer rcancel()
			if _, err := s.RefreshProjects(rctx); err != nil {
				log.Printf("linksvc: initial project postcode sync: %v", err)
			}
		}()
	}
	ms.OnDisconnect = func(err error) {
		s.mu.Lock()
		s.connected = false
		s.connecting = wsCtx.Err() == nil
		if err != nil && wsCtx.Err() == nil {
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		s.sendAppHint(map[string]any{"op": "link_hint", "kind": "status"})
	}
	ms.OnFrame = s.handleWSFrame

	go ms.Run(wsCtx)
}

func (s *Service) stopWS() {
	s.mu.Lock()
	cancel := s.wsCancel
	s.wsCancel = nil
	s.ws = nil
	s.connected = false
	s.connecting = false
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// sendAppHint enqueues a hint for serialized FIFO delivery to app.sock so terminal
// sync_progress updates never race behind earlier counts and a dead socket never blocks callers.
func (s *Service) sendAppHint(payload map[string]any) {
	item := maps.Clone(payload)
	s.hintMu.Lock()
	defer s.hintMu.Unlock()
	if s.appSockPath == nil {
		return
	}

	if kind, _ := item["kind"].(string); kind == "sync_progress" {
		pid, _ := item["project_id"].(string)
		phase, _ := item["phase"].(string)
		terminal := phase == string(linksync.PhaseDone) || phase == string(linksync.PhaseError)
		if terminal {
			filtered := s.hintQueue[:0]
			for _, q := range s.hintQueue {
				if isIntermediateSyncHint(q, pid) {
					continue
				}
				filtered = append(filtered, q)
			}
			s.hintQueue = filtered
		} else {
			for i, q := range s.hintQueue {
				if isIntermediateSyncHint(q, pid) {
					s.hintQueue[i] = item
					if !s.hintDraining {
						s.hintDraining = true
						go s.drainAppHints()
					}
					return
				}
			}
		}
	}

	if len(s.hintQueue) >= maxHintQueue {
		dropped := false
		for i, q := range s.hintQueue {
			if k, _ := q["kind"].(string); k == "sync_progress" || k == "status" {
				s.hintQueue = append(s.hintQueue[:i], s.hintQueue[i+1:]...)
				dropped = true
				break
			}
		}
		if !dropped {
			s.hintQueue = s.hintQueue[1:]
		}
	}
	s.hintQueue = append(s.hintQueue, item)
	if !s.hintDraining {
		s.hintDraining = true
		go s.drainAppHints()
	}
}

func isIntermediateSyncHint(q map[string]any, projectID string) bool {
	if k, _ := q["kind"].(string); k != "sync_progress" {
		return false
	}
	if pid, _ := q["project_id"].(string); pid != projectID {
		return false
	}
	phase, _ := q["phase"].(string)
	return phase != string(linksync.PhaseDone) && phase != string(linksync.PhaseError)
}

func (s *Service) drainAppHints() {
	for {
		s.hintMu.Lock()
		if len(s.hintQueue) == 0 {
			s.hintDraining = false
			s.hintMu.Unlock()
			return
		}
		item := s.hintQueue[0]
		s.hintQueue = s.hintQueue[1:]
		sockFn := s.appSockPath
		timeout := s.hintTimeout
		logFn := s.hintLog
		s.hintMu.Unlock()

		if sockFn == nil {
			continue
		}
		sock := sockFn()
		if sock == "" {
			continue
		}
		if timeout <= 0 {
			timeout = defaultHintTimeout
		}
		s.deliverAppHint(sock, timeout, logFn, item)
	}
}

func (s *Service) deliverAppHint(sock string, timeout time.Duration, logFn func(string, ...any), payload map[string]any) {
	kind := payload["kind"]
	conn, err := ipc.Dial(sock, timeout)
	if err != nil {
		if logFn != nil {
			logFn("linksvc: app hint (%v) dial %s: %v", kind, sock, err)
		}
		return
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(payload); err != nil {
		if logFn != nil {
			logFn("linksvc: app hint (%v) write: %v", kind, err)
		}
		return
	}
	var ack struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(conn).Decode(&ack); err != nil {
		if logFn != nil {
			logFn("linksvc: app hint (%v) ack: %v", kind, err)
		}
		return
	}
	if !ack.OK && logFn != nil {
		logFn("linksvc: app hint (%v) rejected: %s", kind, ack.Error)
	}
}

func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	unreadByProj := make(map[string]int, len(s.state.Unread))
	unreadTotal := 0
	for pid, ids := range s.state.Unread {
		if len(ids) > 0 {
			unreadByProj[pid] = len(ids)
			unreadTotal += len(ids)
		}
	}
	st := Status{
		Configured:      s.cfg.Configured(),
		ServerURL:       s.cfg.ServerURL,
		AccountID:       s.cfg.AccountID,
		AccountName:     s.cfg.AccountName,
		DeviceID:        s.cfg.DeviceID,
		DeviceName:      s.cfg.DeviceName,
		ReaderURL:       link.ReaderURL(s.cfg.ServerURL, s.cfg.AccountID),
		Connected:       s.connected,
		Connecting:      s.connecting,
		LastError:       s.lastErr,
		UnreadCount:     unreadTotal,
		UnreadByProject: unreadByProj,
		ServedPostcodes: slices.Clone(s.servedPostcodes),
		Notices:         slices.Clone(s.state.Notices),
	}
	if len(s.syncProgress) > 0 {
		st.SyncProgress = maps.Clone(s.syncProgress)
	}
	if s.cfg.Pending != nil {
		st.PendingDevice = &PendingDeviceView{
			ID:         s.cfg.Pending.ID,
			AccountID:  s.cfg.Pending.AccountID,
			Code:       s.cfg.Pending.Code,
			DeviceName: s.cfg.Pending.DeviceName,
			Name:       s.cfg.Pending.DeviceName,
			ExpiresAt:  s.cfg.Pending.ExpiresAt,
		}
	}
	return st
}

// Serve listens for local IPC requests on link.sock.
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
	_ = conn.SetDeadline(time.Now().Add(ipcDeadline))
	var req request
	if err := json.NewDecoder(conn).Decode(&req); err != nil {
		writeErr(conn, "linksvc: "+err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), ipcDeadline)
	defer cancel()

	reply := s.dispatch(ctx, req)
	_ = json.NewEncoder(conn).Encode(reply)
}

func writeErr(conn net.Conn, msg string) {
	_ = json.NewEncoder(conn).Encode(map[string]any{"ok": false, "error": msg})
}

func errResp(err error) map[string]any {
	return map[string]any{"ok": false, "error": err.Error()}
}

func (s *Service) dispatch(ctx context.Context, req request) map[string]any {
	switch req.Op {
	case "status":
		return map[string]any{"ok": true, "status": s.Status()}

	case "reconnect":
		s.mu.Lock()
		ws := s.ws
		configured := s.cfg.Configured()
		s.mu.Unlock()
		if ws != nil {
			ws.ReconnectNow()
		} else if configured {
			s.startWS()
		}
		return map[string]any{"ok": true}

	case "refresh_projects":
		pcs, err := s.RefreshProjects(ctx)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "postcodes": pcs}

	case "dismiss_notice":
		s.mu.Lock()
		if req.MailID == "" {
			s.state.Notices = []RejectionNotice{}
		} else {
			filtered := make([]RejectionNotice, 0, len(s.state.Notices))
			for _, n := range s.state.Notices {
				if n.MailID != req.MailID {
					filtered = append(filtered, n)
				}
			}
			s.state.Notices = filtered
		}
		_ = saveDeviceState(s.statePath, s.state)
		s.mu.Unlock()
		return map[string]any{"ok": true}

	case "join":
		st, err := s.handleJoin(ctx, req)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "status": st}

	case "device_request":
		pd, err := s.handleDeviceRequest(ctx, req)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "pending": pd}

	case "device_poll":
		approved, st, err := s.handleDevicePoll(ctx)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "approved": approved, "status": st}

	case "device_cancel_request":
		s.mu.Lock()
		s.cfg.Pending = nil
		if !s.cfg.Configured() {
			s.cfg.PrivateKey = nil
		}
		_ = link.SaveDeviceConfig(s.cfgPath, s.cfg)
		s.mu.Unlock()
		return map[string]any{"ok": true}

	case "devices_list":
		devs, pends, err := s.handleDevicesList(ctx)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "devices": devs, "pending": pends}

	case "device_approve":
		dev, err := s.handleDeviceApprove(ctx, req)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "device": dev}

	case "device_revoke":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		if err := client.RevokeDevice(ctx, req.DeviceID); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "device_delete":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		devID := strings.TrimSpace(req.DeviceID)
		if !link.ValidID(devID) {
			return errResp(errors.New("linksvc: invalid device_id"))
		}
		if err := client.DeleteDevice(ctx, devID); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "disconnect":
		s.handleDisconnect()
		return map[string]any{"ok": true}

	case "contacts_list":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		raw, err := client.ListContacts(ctx)
		if err != nil {
			return errResp(err)
		}
		out := make([]ContactView, len(raw))
		for i, c := range raw {
			out[i] = ContactView{Peer: c.Contact.Peer, Email: c.Email, Name: c.Name, Paired: c.Paired, AddedAt: c.Contact.AddedAt}
		}
		return map[string]any{"ok": true, "contacts": out}

	case "contact_add":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		c, err := client.AddContact(ctx, strings.TrimSpace(req.Peer), strings.TrimSpace(req.Email))
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "contact": ContactView{Peer: c.Contact.Peer, Email: c.Email, Name: c.Name, Paired: c.Paired, AddedAt: c.Contact.AddedAt}}

	case "contact_remove":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		if err := client.RemoveContact(ctx, req.Peer); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "contact_postcodes":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		res, err := client.ListContactPostcodes(ctx, req.Peer)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "owner": res.Owner, "postcodes": res.Postcodes}

	case "postcodes_list":
		pcs, err := s.handlePostcodesList(ctx)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "postcodes": pcs}

	case "postcode_ensure":
		proj, err := s.findProject(req.ProjectID)
		if err != nil {
			return errResp(err)
		}
		pc, err := s.ensureProjectPostcode(ctx, proj)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "postcode": pc}

	case "postcode_share":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		if err := client.SharePostcode(ctx, req.PostcodeID, req.Peer); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "postcode_revoke":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		if err := client.RevokePostcodeAccess(ctx, req.PostcodeID, req.Peer); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "grants_list":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		raw, err := client.ListGrants(ctx)
		if err != nil {
			return errResp(err)
		}
		out := make([]GrantView, len(raw))
		for i, g := range raw {
			out[i] = GrantView{ID: g.ID, Label: g.Label, CreatedAt: g.CreatedAt, ExpiresAt: g.ExpiresAt, RevokedAt: g.RevokedAt}
		}
		return map[string]any{"ok": true, "grants": out}

	case "grant_create":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		exp, err := time.Parse(time.RFC3339, req.ExpiresAt)
		if err != nil {
			return errResp(fmt.Errorf("linksvc: invalid expires_at: %w", err))
		}
		resp, err := client.CreateGrant(ctx, req.Label, exp)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{
			"ok":    true,
			"grant": GrantView{ID: resp.Grant.ID, Label: resp.Grant.Label, CreatedAt: resp.Grant.CreatedAt, ExpiresAt: resp.Grant.ExpiresAt, RevokedAt: resp.Grant.RevokedAt},
			"token": resp.Token,
		}

	case "grant_rotate":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		var expPtr *time.Time
		if req.ExpiresAt != "" {
			t, err := time.Parse(time.RFC3339, req.ExpiresAt)
			if err != nil {
				return errResp(fmt.Errorf("linksvc: invalid expires_at: %w", err))
			}
			expPtr = &t
		}
		resp, err := client.RotateGrant(ctx, req.GrantID, expPtr)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{
			"ok":    true,
			"grant": GrantView{ID: resp.Grant.ID, Label: resp.Grant.Label, CreatedAt: resp.Grant.CreatedAt, ExpiresAt: resp.Grant.ExpiresAt, RevokedAt: resp.Grant.RevokedAt},
			"token": resp.Token,
		}

	case "grant_revoke":
		client, _, err := s.requireClient()
		if err != nil {
			return errResp(err)
		}
		if err := client.RevokeGrant(ctx, req.GrantID); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "mail_send":
		mailID, sentAt, err := s.handleMailSend(ctx, req)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "mailId": mailID, "sentAt": sentAt.Format(time.RFC3339)}

	case "mail_mark_read":
		if err := s.handleMailMarkRead(ctx, req.ProjectID, req.MailID); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "mail_unread":
		s.mu.Lock()
		byProj := map[string]int{}
		ids := map[string][]string{}
		total := 0
		for pid, list := range s.state.Unread {
			if len(list) > 0 {
				byProj[pid] = len(list)
				ids[pid] = slices.Clone(list)
				total += len(list)
			}
		}
		s.mu.Unlock()
		return map[string]any{"ok": true, "total": total, "byProject": byProj, "unreadIds": ids}

	case "objects_list":
		objs, err := s.handleObjectsList(ctx)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "objects": objs}

	case "sync_status":
		st, err := s.handleSyncStatus(req.ProjectID)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "sync": st}

	case "sync_check":
		ahead, base, latest, err := s.handleSyncCheck(ctx, req.ProjectID)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "ahead": ahead, "localBase": base, "serverLatest": latest}

	case "sync_attach":
		st, err := s.handleSyncAttach(ctx, req)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "sync": st}

	case "sync_detach":
		if err := s.handleSyncDetach(req.ProjectID); err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true}

	case "sync_run":
		res, err := s.handleSyncRun(ctx, req.ProjectID)
		if err != nil {
			return errResp(err)
		}
		return map[string]any{"ok": true, "result": res}

	case "sync_auto_match":
		origin, match, err := s.handleSyncAutoMatch(ctx, req.ProjectID)
		if err != nil {
			return errResp(err)
		}
		resp := map[string]any{"ok": true, "origin": origin}
		if match != nil {
			resp["match"] = match
		}
		return resp

	default:
		return map[string]any{"ok": false, "error": "linksvc: unknown op " + req.Op}
	}
}

func (s *Service) requireClient() (*link.Client, link.DeviceConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.Configured() || s.client == nil {
		return nil, link.DeviceConfig{}, errors.New("linksvc: device is not connected to Sankasten Link")
	}
	return s.client, s.cfg, nil
}

func (s *Service) handleJoin(ctx context.Context, req request) (Status, error) {
	serverURL := strings.TrimSpace(req.ServerURL)
	if serverURL == "" {
		serverURL = link.DefaultServerURL
	}
	pub, priv, err := link.GenerateKeyPair()
	if err != nil {
		return Status{}, err
	}
	cl := link.NewClient(serverURL)
	resp, err := cl.Join(ctx, strings.TrimSpace(req.InviteCode), strings.TrimSpace(req.DeviceName), pub)
	if err != nil {
		return Status{}, err
	}

	cfg := link.DeviceConfig{
		V:           link.FormatVersion,
		ServerURL:   serverURL,
		AccountID:   resp.Account.ID,
		AccountName: resp.Account.Name,
		DeviceID:    resp.Device.ID,
		DeviceName:  resp.Device.Name,
		PrivateKey:  priv,
	}
	cl.SetCredentials(cfg.DeviceID, cfg.PrivateKey, "", time.Time{}, func(sess link.Session) {
		cfg.SessionToken = sess.Token
		cfg.SessionExpiresAt = sess.ExpiresAt
	})
	if _, err := cl.EnsureSession(ctx, true); err != nil {
		return Status{}, err
	}
	if err := link.SaveDeviceConfig(s.cfgPath, cfg); err != nil {
		return Status{}, err
	}

	s.mu.Lock()
	s.cfg = cfg
	s.lastErr = ""
	s.initClientLocked(cfg)
	s.mu.Unlock()

	s.startWS()
	return s.Status(), nil
}

func (s *Service) handleDeviceRequest(ctx context.Context, req request) (PendingDeviceView, error) {
	serverURL := strings.TrimSpace(req.ServerURL)
	if serverURL == "" {
		serverURL = link.DefaultServerURL
	}
	pub, priv, err := link.GenerateKeyPair()
	if err != nil {
		return PendingDeviceView{}, err
	}
	cl := link.NewClient(serverURL)
	pd, err := cl.RequestDeviceAdd(ctx, strings.TrimSpace(req.AccountID), strings.TrimSpace(req.DeviceName), pub)
	if err != nil {
		return PendingDeviceView{}, err
	}
	cfg := link.DeviceConfig{
		V:          link.FormatVersion,
		ServerURL:  serverURL,
		AccountID:  pd.AccountID,
		DeviceName: pd.Name,
		PrivateKey: priv,
		Pending: &link.PendingEnrollment{
			ID:         pd.ID,
			AccountID:  pd.AccountID,
			Code:       pd.Code,
			DeviceName: pd.Name,
			ExpiresAt:  pd.ExpiresAt,
		},
	}
	if err := link.SaveDeviceConfig(s.cfgPath, cfg); err != nil {
		return PendingDeviceView{}, err
	}
	s.mu.Lock()
	s.cfg = cfg
	s.mu.Unlock()
	return PendingDeviceView{
		ID:         pd.ID,
		AccountID:  pd.AccountID,
		Code:       pd.Code,
		DeviceName: pd.Name,
		Name:       pd.Name,
		CreatedAt:  pd.CreatedAt,
		ExpiresAt:  pd.ExpiresAt,
	}, nil
}

func (s *Service) handleDevicePoll(ctx context.Context) (bool, Status, error) {
	s.mu.Lock()
	cfg := s.cfg
	s.mu.Unlock()
	if cfg.Pending == nil {
		return cfg.Configured(), s.Status(), nil
	}
	cl := link.NewClient(cfg.ServerURL)
	pd, err := cl.GetPendingDevice(ctx, cfg.Pending.ID)
	if err != nil {
		return false, s.Status(), err
	}
	if pd.ApprovedDeviceID == "" {
		return false, s.Status(), nil
	}
	cfg.DeviceID = pd.ApprovedDeviceID
	cfg.Pending = nil
	cl.SetCredentials(cfg.DeviceID, cfg.PrivateKey, "", time.Time{}, func(sess link.Session) {
		cfg.SessionToken = sess.Token
		cfg.SessionExpiresAt = sess.ExpiresAt
	})
	if _, err := cl.EnsureSession(ctx, true); err != nil {
		return false, s.Status(), err
	}
	if me, err := cl.Me(ctx); err == nil {
		cfg.AccountName = me.Account.Name
		cfg.DeviceName = me.Device.Name
	}
	if err := link.SaveDeviceConfig(s.cfgPath, cfg); err != nil {
		return false, s.Status(), err
	}
	s.mu.Lock()
	s.cfg = cfg
	s.lastErr = ""
	s.initClientLocked(cfg)
	s.mu.Unlock()

	s.startWS()
	return true, s.Status(), nil
}

func (s *Service) handleDevicesList(ctx context.Context) ([]DeviceView, []PendingDeviceView, error) {
	client, cfg, err := s.requireClient()
	if err != nil {
		return nil, nil, err
	}
	devs, err := client.ListDevices(ctx)
	if err != nil {
		return nil, nil, err
	}
	pends, err := client.ListPendingDevices(ctx)
	if err != nil {
		return nil, nil, err
	}
	devViews := make([]DeviceView, len(devs))
	for i, d := range devs {
		devViews[i] = DeviceView{
			ID:         d.ID,
			Name:       d.Name,
			CreatedAt:  d.CreatedAt,
			ApprovedBy: d.ApprovedBy,
			RevokedAt:  d.RevokedAt,
			IsCurrent:  d.ID == cfg.DeviceID,
		}
	}
	pendViews := make([]PendingDeviceView, len(pends))
	for i, p := range pends {
		pendViews[i] = PendingDeviceView{
			ID:         p.ID,
			AccountID:  p.AccountID,
			Code:       p.Code,
			DeviceName: p.Name,
			Name:       p.Name,
			CreatedAt:  p.CreatedAt,
			ExpiresAt:  p.ExpiresAt,
		}
	}
	return devViews, pendViews, nil
}

func (s *Service) handleDeviceApprove(ctx context.Context, req request) (DeviceView, error) {
	client, cfg, err := s.requireClient()
	if err != nil {
		return DeviceView{}, err
	}
	dev, err := client.ApproveDevice(ctx, strings.ToUpper(strings.TrimSpace(req.Code)), strings.TrimSpace(req.PendingID))
	if err != nil {
		return DeviceView{}, err
	}
	return DeviceView{
		ID:         dev.ID,
		Name:       dev.Name,
		CreatedAt:  dev.CreatedAt,
		ApprovedBy: dev.ApprovedBy,
		RevokedAt:  dev.RevokedAt,
		IsCurrent:  dev.ID == cfg.DeviceID,
	}, nil
}

func (s *Service) handleDisconnect() {
	s.stopWS()
	s.mu.Lock()
	s.cfg = link.DeviceConfig{V: link.FormatVersion, ServerURL: link.DefaultServerURL}
	s.client = nil
	s.lastErr = ""
	s.servedPostcodes = []string{}
	s.postcodeProjects = map[string]string{}
	_ = os.Remove(s.cfgPath)
	s.mu.Unlock()
}

func (s *Service) handlePostcodesList(ctx context.Context) ([]PostcodeView, error) {
	client, _, err := s.requireClient()
	if err != nil {
		return nil, err
	}
	pcs, err := client.ListPostcodes(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]link.Postcode, len(pcs))
	for _, pc := range pcs {
		byID[pc.ID] = pc
	}
	s.mu.Lock()
	pcToProj := make(map[string]string, len(s.postcodeProjects))
	for k, v := range s.postcodeProjects {
		pcToProj[k] = v
	}
	s.mu.Unlock()
	return s.buildPostcodeViews(byID, pcToProj), nil
}

func (s *Service) handleObjectsList(ctx context.Context) ([]ObjectView, error) {
	client, _, err := s.requireClient()
	if err != nil {
		return nil, err
	}
	objs, err := client.ListObjects(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	objToProj := map[string]string{}
	for pid, st := range s.state.Sync {
		if st != nil && st.ObjectID != "" {
			objToProj[st.ObjectID] = pid
		}
	}
	s.mu.Unlock()
	out := make([]ObjectView, len(objs))
	for i, o := range objs {
		out[i] = ObjectView{
			ID:                o.ID,
			Name:              o.Name,
			Origin:            o.Origin,
			Latest:            o.Latest,
			CreatedAt:         o.CreatedAt,
			AttachedProjectID: objToProj[o.ID],
		}
	}
	return out, nil
}

func (s *Service) handleSyncStatus(projectID string) (SyncStatusView, error) {
	proj, err := s.findProject(projectID)
	if err != nil {
		return SyncStatusView{}, err
	}
	origin := s.originOf(proj.Path)
	s.mu.Lock()
	st := s.state.Sync[proj.ID]
	prog, syncing := s.syncProgress[proj.ID]
	s.mu.Unlock()

	view := SyncStatusView{
		ProjectID:    proj.ID,
		Origin:       origin,
		Conflicts:    []linksync.Conflict{},
		SkippedFiles: []linksync.SkippedFile{},
		Syncing:      syncing,
	}
	if syncing {
		p := prog
		view.Progress = &p
	}
	if st == nil || st.ObjectID == "" {
		return view, nil
	}
	view.Attached = true
	view.ObjectID = st.ObjectID
	view.ObjectName = st.ObjectName
	view.LocalBase = st.LocalBase
	view.Conflicts = linksync.UnresolvedBlockingConflicts(proj.Path, st.Conflicts)
	if view.Conflicts == nil {
		view.Conflicts = []linksync.Conflict{}
	}
	if st.Skipped != nil {
		view.SkippedFiles = slices.Clone(st.Skipped)
	}
	if !st.LastSyncAt.IsZero() {
		t := st.LastSyncAt
		view.LastSyncAt = &t
	}
	view.LastError = st.LastError
	return view, nil
}

func (s *Service) handleSyncCheck(ctx context.Context, projectID string) (ahead bool, localBase int, serverLatest int, err error) {
	client, _, err := s.requireClient()
	if err != nil {
		return false, 0, 0, err
	}
	s.mu.Lock()
	st := s.state.Sync[projectID]
	s.mu.Unlock()
	if st == nil || st.ObjectID == "" {
		return false, 0, 0, nil
	}
	ahead, latest, err := linksync.CheckAhead(ctx, client, *st)
	return ahead, st.LocalBase, latest, err
}

func (s *Service) handleSyncAttach(ctx context.Context, req request) (SyncStatusView, error) {
	client, _, err := s.requireClient()
	if err != nil {
		return SyncStatusView{}, err
	}
	proj, err := s.findProject(req.ProjectID)
	if err != nil {
		return SyncStatusView{}, err
	}
	origin := s.originOf(proj.Path)
	var obj link.Object
	switch {
	case req.ObjectID != "":
		obj, err = client.GetObject(ctx, req.ObjectID)
		if err != nil {
			return SyncStatusView{}, err
		}
	case req.CreateName != "":
		obj, err = client.CreateObject(ctx, strings.TrimSpace(req.CreateName), origin)
		if err != nil {
			return SyncStatusView{}, err
		}
	default:
		// Auto-match by origin if available, else create a new object named after the project.
		if origin != "" {
			objs, err := client.ListObjects(ctx)
			if err != nil {
				return SyncStatusView{}, err
			}
			for _, o := range objs {
				if o.Origin == origin {
					obj = o
					break
				}
			}
		}
		if obj.ID == "" {
			obj, err = client.CreateObject(ctx, proj.Name, origin)
			if err != nil {
				return SyncStatusView{}, err
			}
		}
	}

	s.mu.Lock()
	for pid, existing := range s.state.Sync {
		if pid != proj.ID && existing != nil && existing.ObjectID == obj.ID {
			s.mu.Unlock()
			return SyncStatusView{}, fmt.Errorf("linksvc: object %s is already attached to another project on this device", obj.ID)
		}
	}
	s.state.Sync[proj.ID] = &linksync.ProjectSyncState{
		ObjectID:   obj.ID,
		ObjectName: obj.Name,
		LocalBase:  0,
	}
	_ = saveDeviceState(s.statePath, s.state)
	s.mu.Unlock()

	return s.handleSyncStatus(proj.ID)
}

func (s *Service) handleSyncDetach(projectID string) error {
	s.mu.Lock()
	delete(s.state.Sync, projectID)
	err := saveDeviceState(s.statePath, s.state)
	s.mu.Unlock()
	return err
}

func cloneSyncState(st linksync.ProjectSyncState) linksync.ProjectSyncState {
	cp := st
	cp.LastSynced = slices.Clone(st.LastSynced)
	cp.HashCache = maps.Clone(st.HashCache)
	cp.Skipped = slices.Clone(st.Skipped)
	cp.Conflicts = slices.Clone(st.Conflicts)
	return cp
}

func syncProgressHint(proj project.Project, p linksync.SyncProgress) map[string]any {
	m := map[string]any{
		"op":           "link_hint",
		"kind":         "sync_progress",
		"project_id":   proj.ID,
		"project_name": proj.Name,
		"phase":        string(p.Phase),
		"done":         p.Done,
		"total":        p.Total,
	}
	if p.Error != "" {
		m["error"] = p.Error
	}
	return m
}

func (s *Service) handleSyncRun(ctx context.Context, projectID string) (linksync.SyncResult, error) {
	client, cfg, err := s.requireClient()
	if err != nil {
		return linksync.SyncResult{}, err
	}
	proj, err := s.findProject(projectID)
	if err != nil {
		return linksync.SyncResult{}, err
	}
	s.mu.Lock()
	st := s.state.Sync[proj.ID]
	if st == nil || st.ObjectID == "" {
		s.mu.Unlock()
		return linksync.SyncResult{}, errors.New("linksvc: project is not attached to an object")
	}
	if _, active := s.syncProgress[proj.ID]; active {
		s.mu.Unlock()
		return linksync.SyncResult{}, fmt.Errorf("linksvc: sync is already running for project %s", proj.ID)
	}
	// Deep-clone state while holding no lock across network I/O, then store back.
	working := cloneSyncState(*st)
	initialProg := linksync.SyncProgress{
		ProjectID: proj.ID,
		Phase:     linksync.PhaseScanning,
		UpdatedAt: time.Now().UTC(),
	}
	s.syncProgress[proj.ID] = initialProg
	s.mu.Unlock()

	var (
		terminalSent bool
		lastPhase    linksync.SyncPhase
		lastHintAt   time.Time
	)
	defer func() {
		s.mu.Lock()
		delete(s.syncProgress, proj.ID)
		s.mu.Unlock()
		if !terminalSent {
			s.sendAppHint(syncProgressHint(proj, linksync.SyncProgress{
				ProjectID: proj.ID,
				Phase:     linksync.PhaseError,
				Error:     "linksvc: sync stopped unexpectedly",
			}))
		}
	}()

	onProgress := func(p linksync.SyncProgress) {
		// Terminal hints are emitted after state is persisted so subsequent status reads see the final result.
		if p.Phase == linksync.PhaseDone || p.Phase == linksync.PhaseError {
			return
		}
		s.mu.Lock()
		s.syncProgress[proj.ID] = p
		s.mu.Unlock()

		now := time.Now()
		shouldSend := p.Phase != lastPhase ||
			(p.Total > 0 && p.Done >= p.Total) ||
			now.Sub(lastHintAt) >= syncProgressThrottle
		if !shouldSend {
			return
		}
		lastPhase = p.Phase
		lastHintAt = now
		s.sendAppHint(syncProgressHint(proj, p))
	}

	res, syncErr := linksync.SyncProjectWithOptions(ctx, client, cfg.DeviceID, cfg.DeviceName, proj, &working, linksync.SyncOptions{
		OnProgress: onProgress,
	})

	s.mu.Lock()
	delete(s.syncProgress, proj.ID)
	if cur, ok := s.state.Sync[proj.ID]; ok && cur != nil && cur.ObjectID == working.ObjectID {
		s.state.Sync[proj.ID] = &working
		_ = saveDeviceState(s.statePath, s.state)
	}
	s.mu.Unlock()

	terminalSent = true
	if syncErr != nil {
		s.sendAppHint(syncProgressHint(proj, linksync.SyncProgress{
			ProjectID: proj.ID,
			Phase:     linksync.PhaseError,
			Error:     syncErr.Error(),
			UpdatedAt: time.Now().UTC(),
		}))
	} else {
		s.sendAppHint(syncProgressHint(proj, linksync.SyncProgress{
			ProjectID: proj.ID,
			Phase:     linksync.PhaseDone,
			UpdatedAt: time.Now().UTC(),
		}))
	}

	return res, syncErr
}

func (s *Service) handleSyncAutoMatch(ctx context.Context, projectID string) (string, *ObjectView, error) {
	client, _, err := s.requireClient()
	if err != nil {
		return "", nil, err
	}
	proj, err := s.findProject(projectID)
	if err != nil {
		return "", nil, err
	}
	origin := s.originOf(proj.Path)
	if origin == "" {
		return "", nil, nil
	}
	objs, err := client.ListObjects(ctx)
	if err != nil {
		return origin, nil, err
	}
	for _, o := range objs {
		if o.Origin == origin {
			ov := ObjectView{
				ID:        o.ID,
				Name:      o.Name,
				Origin:    o.Origin,
				Latest:    o.Latest,
				CreatedAt: o.CreatedAt,
			}
			return origin, &ov, nil
		}
	}
	return origin, nil, nil
}

func (s *Service) findProject(projectID string) (project.Project, error) {
	if projectID == "" {
		return project.Project{}, errors.New("linksvc: project_id is required")
	}
	projs, err := s.projects()
	if err != nil {
		return project.Project{}, fmt.Errorf("linksvc: listing projects: %w", err)
	}
	for _, p := range projs {
		if p.ID == projectID {
			return p, nil
		}
	}
	return project.Project{}, fmt.Errorf("linksvc: unknown project %q", projectID)
}
