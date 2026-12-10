// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksvc

import (
	"bufio"
	"crypto/ed25519"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/faizalv/lemongrass/internal/link"
)

const testWSGUID = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"

// fakeLinkServer is a self-contained in-process Sankasten Link v1 server for multi-device
// integration tests in CI without needing Postgres or external processes.
type fakeLinkServer struct {
	srv *httptest.Server

	mu            sync.Mutex
	invites       map[string]fakeInvite
	accounts      map[string]link.Account
	accountEmails map[string]string
	devices       map[string]link.Device
	pending       map[string]link.PendingDevice
	challenges    map[string]link.Challenge
	sessions      map[string]link.Session
	contacts      map[string]map[string]link.Contact
	postcodes     map[string]link.Postcode
	pcAccess      map[string]map[string]bool
	grants        map[string]link.Grant
	objects       map[string]link.Object
	versions      map[string][]link.ObjectVersion
	blobs         map[string][]byte // key: accountID + "/" + hash
	mails         map[string]*fakeMail
	sockets       map[string]*fakeWSClient // key: deviceID
	onBlobPut     func(r *http.Request, hash string) (int, string)
}

type fakeInvite struct {
	code  string
	email string
	name  string
	used  bool
}

type fakeMail struct {
	hdr         link.MailHeader
	payload     []byte
	delivered   bool
	read        bool
	handedTo    map[string]bool
	ackedBy     map[string]bool
	deleted     bool
	origFromAcc string
	origFromPC  string
	origToGrant string
	origToPC    string
}

type fakeWSClient struct {
	accountID string
	deviceID  string
	conn      net.Conn
	wmu       sync.Mutex
	postcodes []string
}

func newFakeLinkServer() *fakeLinkServer {
	f := &fakeLinkServer{
		invites:       map[string]fakeInvite{},
		accounts:      map[string]link.Account{},
		accountEmails: map[string]string{},
		devices:       map[string]link.Device{},
		pending:       map[string]link.PendingDevice{},
		challenges:    map[string]link.Challenge{},
		sessions:      map[string]link.Session{},
		contacts:      map[string]map[string]link.Contact{},
		postcodes:     map[string]link.Postcode{},
		pcAccess:      map[string]map[string]bool{},
		grants:        map[string]link.Grant{},
		objects:       map[string]link.Object{},
		versions:      map[string][]link.ObjectVersion{},
		blobs:         map[string][]byte{},
		mails:         map[string]*fakeMail{},
		sockets:       map[string]*fakeWSClient{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serveHTTP))
	return f
}

func (f *fakeLinkServer) Close() {
	f.mu.Lock()
	for _, ws := range f.sockets {
		_ = ws.conn.Close()
	}
	f.mu.Unlock()
	f.srv.Close()
}

func (f *fakeLinkServer) URL() string { return f.srv.URL }

func (f *fakeLinkServer) addInvite(email, name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	code := link.NewID()
	f.invites[code] = fakeInvite{code: code, email: link.NormalizeEmail(email), name: name}
	return code
}

// injectMail injects a mail directly (e.g. a reader question or malformed letter) and delivers to serving sockets.
func (f *fakeLinkServer) injectMail(hdr link.MailHeader, payload []byte) {
	f.mu.Lock()
	fm := &fakeMail{
		hdr:      hdr,
		payload:  slices.Clone(payload),
		handedTo: map[string]bool{},
		ackedBy:  map[string]bool{},
	}
	f.mails[hdr.ID] = fm
	f.deliverLocked(fm)
	f.mu.Unlock()
}

func (f *fakeLinkServer) auth(r *http.Request) (link.Session, bool) {
	scheme, tok, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return link.Session{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	s, ok := f.sessions[strings.TrimSpace(tok)]
	if !ok || time.Now().After(s.ExpiresAt) {
		return link.Session{}, false
	}
	if d, exists := f.devices[s.DeviceID]; !exists || d.RevokedAt != nil {
		return link.Session{}, false
	}
	return s, true
}

func writeJSON(w http.ResponseWriter, code int, v link.Value) {
	b, err := link.Encode(v)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_, _ = w.Write(b)
}

func (f *fakeLinkServer) serveHTTP(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/healthz":
		w.WriteHeader(200)
		_, _ = w.Write([]byte("ok"))
	case p == "/v1/join" && r.Method == http.MethodPost:
		f.handleJoin(w, r)
	case p == "/v1/devices/request" && r.Method == http.MethodPost:
		f.handleDeviceRequest(w, r)
	case strings.HasPrefix(p, "/v1/devices/request/") && r.Method == http.MethodGet:
		f.handleDevicePoll(w, r, strings.TrimPrefix(p, "/v1/devices/request/"))
	case p == "/v1/auth/challenge" && r.Method == http.MethodPost:
		f.handleChallenge(w, r)
	case p == "/v1/auth/signin" && r.Method == http.MethodPost:
		f.handleSignIn(w, r)
	case strings.HasSuffix(p, "/mailbox"):
		f.handleWS(w, r, strings.TrimSuffix(strings.TrimPrefix(p, "/"), "/mailbox"))
	default:
		f.serveAuthed(w, r)
	}
}

func (f *fakeLinkServer) serveAuthed(w http.ResponseWriter, r *http.Request) {
	sess, ok := f.auth(r)
	if !ok {
		http.Error(w, `{"error":"unauthorized"}`, 401)
		return
	}
	p := r.URL.Path
	switch {
	case p == "/v1/me" && r.Method == http.MethodGet:
		f.mu.Lock()
		me := link.MeResponse{Versioned: link.Current(), Account: f.accounts[sess.AccountID], Device: f.devices[sess.DeviceID]}
		f.mu.Unlock()
		writeJSON(w, 200, me)

	case p == "/v1/devices" && r.Method == http.MethodGet:
		f.mu.Lock()
		var list []link.Device
		for _, d := range f.devices {
			if d.AccountID == sess.AccountID {
				list = append(list, d)
			}
		}
		f.mu.Unlock()
		writeJSON(w, 200, link.DeviceList{Versioned: link.Current(), Devices: list})

	case p == "/v1/devices/pending" && r.Method == http.MethodGet:
		f.mu.Lock()
		var list []link.PendingDevice
		for _, pd := range f.pending {
			if pd.AccountID == sess.AccountID && pd.ApprovedDeviceID == "" {
				list = append(list, pd)
			}
		}
		f.mu.Unlock()
		writeJSON(w, 200, link.PendingDeviceList{Versioned: link.Current(), Pending: list})

	case p == "/v1/devices/approve" && r.Method == http.MethodPost:
		f.handleDeviceApprove(w, r, sess)

	case strings.HasPrefix(p, "/v1/devices/") && strings.HasSuffix(p, "/revoke") && r.Method == http.MethodPost:
		devID := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/devices/"), "/revoke")
		f.mu.Lock()
		d, exists := f.devices[devID]
		if !exists || d.AccountID != sess.AccountID {
			f.mu.Unlock()
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		now := time.Now().UTC()
		d.RevokedAt = &now
		f.devices[devID] = d
		if ws, ok := f.sockets[devID]; ok {
			_ = ws.conn.Close()
		}
		f.mu.Unlock()
		w.WriteHeader(204)

	case strings.HasPrefix(p, "/v1/devices/") && r.Method == http.MethodDelete:
		devID := strings.TrimPrefix(p, "/v1/devices/")
		if !link.ValidID(devID) {
			http.Error(w, `{"error":"invalid device id"}`, 400)
			return
		}
		f.mu.Lock()
		d, exists := f.devices[devID]
		if !exists {
			f.mu.Unlock()
			http.Error(w, `{"error":"device not found"}`, 404)
			return
		}
		if d.AccountID != sess.AccountID {
			f.mu.Unlock()
			http.Error(w, `{"error":"cannot delete device of another account"}`, 403)
			return
		}
		if d.RevokedAt == nil {
			f.mu.Unlock()
			http.Error(w, `{"error":"device must be revoked before deletion"}`, 409)
			return
		}
		delete(f.devices, devID)
		for tok, s := range f.sessions {
			if s.DeviceID == devID {
				delete(f.sessions, tok)
			}
		}
		f.mu.Unlock()
		w.WriteHeader(204)

	case p == "/v1/contacts" && r.Method == http.MethodPost:
		f.handleContactAdd(w, r, sess)
	case p == "/v1/contacts" && r.Method == http.MethodGet:
		f.handleContactsList(w, sess)
	case strings.HasPrefix(p, "/v1/contacts/") && strings.HasSuffix(p, "/postcodes") && r.Method == http.MethodGet:
		peer := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/contacts/"), "/postcodes")
		f.handleContactPostcodes(w, sess, peer)
	case strings.HasPrefix(p, "/v1/contacts/") && r.Method == http.MethodDelete:
		peer := strings.TrimPrefix(p, "/v1/contacts/")
		f.mu.Lock()
		delete(f.contacts[sess.AccountID], peer)
		f.mu.Unlock()
		w.WriteHeader(204)

	case p == "/v1/postcodes" && r.Method == http.MethodPost:
		f.handlePostcodeCreate(w, r, sess)
	case p == "/v1/postcodes" && r.Method == http.MethodGet:
		f.handlePostcodesList(w, sess)
	case strings.HasPrefix(p, "/v1/postcodes/") && strings.Contains(p, "/access/"):
		rest := strings.TrimPrefix(p, "/v1/postcodes/")
		pcID, peer, _ := strings.Cut(rest, "/access/")
		f.handlePostcodeAccess(w, r, sess, pcID, peer)

	case p == "/v1/grants" && r.Method == http.MethodPost:
		f.handleGrantCreate(w, r, sess)
	case p == "/v1/grants" && r.Method == http.MethodGet:
		f.handleGrantsList(w, sess)
	case strings.HasPrefix(p, "/v1/grants/") && strings.HasSuffix(p, "/rotate") && r.Method == http.MethodPost:
		gid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/grants/"), "/rotate")
		f.handleGrantRotate(w, r, sess, gid)
	case strings.HasPrefix(p, "/v1/grants/") && strings.HasSuffix(p, "/revoke") && r.Method == http.MethodPost:
		gid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/grants/"), "/revoke")
		f.mu.Lock()
		g, exists := f.grants[gid]
		if !exists || g.AccountID != sess.AccountID {
			f.mu.Unlock()
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		now := time.Now().UTC()
		g.RevokedAt = &now
		f.grants[gid] = g
		f.mu.Unlock()
		w.WriteHeader(204)

	case p == "/v1/mail" && r.Method == http.MethodPost:
		f.handleMailSend(w, r, sess)
	case strings.HasPrefix(p, "/v1/mail/") && strings.HasSuffix(p, "/payload") && r.Method == http.MethodGet:
		mid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/mail/"), "/payload")
		f.mu.Lock()
		fm, ok := f.mails[mid]
		if !ok || fm.deleted || fm.hdr.To != sess.AccountID {
			f.mu.Unlock()
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		payload := slices.Clone(fm.payload)
		f.mu.Unlock()
		w.WriteHeader(200)
		_, _ = w.Write(payload)
	case strings.HasPrefix(p, "/v1/mail/") && strings.HasSuffix(p, "/ack") && r.Method == http.MethodPost:
		mid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/mail/"), "/ack")
		f.mu.Lock()
		f.handleAckLocked(sess.DeviceID, mid)
		f.mu.Unlock()
		w.WriteHeader(204)
	case strings.HasPrefix(p, "/v1/mail/") && strings.HasSuffix(p, "/read") && r.Method == http.MethodPost:
		mid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/mail/"), "/read")
		f.mu.Lock()
		f.handleReadLocked(mid)
		f.mu.Unlock()
		w.WriteHeader(204)

	case p == "/v1/objects" && r.Method == http.MethodPost:
		f.handleObjectCreate(w, r, sess)
	case p == "/v1/objects" && r.Method == http.MethodGet:
		f.handleObjectsList(w, sess)
	case p == "/v1/objects/missing" && r.Method == http.MethodPost:
		f.handleObjectsMissing(w, r, sess)
	case strings.HasPrefix(p, "/v1/objects/blobs/") && r.Method == http.MethodPut:
		h := strings.TrimPrefix(p, "/v1/objects/blobs/")
		f.handleBlobPut(w, r, sess, h)
	case strings.HasPrefix(p, "/v1/objects/blobs/") && r.Method == http.MethodGet:
		h := strings.TrimPrefix(p, "/v1/objects/blobs/")
		f.mu.Lock()
		b, ok := f.blobs[sess.AccountID+"/"+h]
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		w.WriteHeader(200)
		_, _ = w.Write(b)
	case strings.HasPrefix(p, "/v1/objects/") && strings.HasSuffix(p, "/versions") && r.Method == http.MethodPost:
		oid := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/objects/"), "/versions")
		f.handleVersionPush(w, r, sess, oid)
	case strings.HasPrefix(p, "/v1/objects/") && strings.Contains(p, "/versions/") && r.Method == http.MethodGet:
		rest := strings.TrimPrefix(p, "/v1/objects/")
		oid, verPart, _ := strings.Cut(rest, "/versions/")
		f.handleVersionGet(w, sess, oid, verPart)
	case strings.HasPrefix(p, "/v1/objects/") && r.Method == http.MethodGet:
		oid := strings.TrimPrefix(p, "/v1/objects/")
		f.mu.Lock()
		obj, ok := f.objects[oid]
		f.mu.Unlock()
		if !ok || obj.AccountID != sess.AccountID {
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		writeJSON(w, 200, obj)
	default:
		http.Error(w, `{"error":"not found"}`, 404)
	}
}

func (f *fakeLinkServer) handleJoin(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var req link.JoinRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad join"}`, 400)
		return
	}
	f.mu.Lock()
	inv, ok := f.invites[req.InviteCode]
	if !ok {
		f.mu.Unlock()
		http.Error(w, `{"error":"unknown invite"}`, 404)
		return
	}
	if inv.used {
		f.mu.Unlock()
		http.Error(w, `{"error":"invite already used"}`, 409)
		return
	}
	inv.used = true
	f.invites[req.InviteCode] = inv
	now := time.Now().UTC()
	accID := link.NewID()
	devID := link.NewID()
	name := inv.name
	if name == "" {
		name = inv.email
	}
	acc := link.Account{Versioned: link.Current(), ID: accID, Name: name, CreatedAt: now}
	dev := link.Device{Versioned: link.Current(), ID: devID, AccountID: accID, Name: req.DeviceName, PublicKey: req.PublicKey, CreatedAt: now}
	f.accounts[accID] = acc
	f.accountEmails[accID] = inv.email
	f.devices[devID] = dev
	f.mu.Unlock()
	writeJSON(w, 201, link.JoinResponse{Versioned: link.Current(), Account: acc, Device: dev})
}

func (f *fakeLinkServer) handleDeviceRequest(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var req link.DeviceAddRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad request"}`, 400)
		return
	}
	f.mu.Lock()
	now := time.Now().UTC()
	pd := link.PendingDevice{
		Versioned: link.Current(),
		ID:        link.NewID(),
		AccountID: req.AccountID,
		Code:      "ABCD2345",
		Name:      req.DeviceName,
		PublicKey: req.PublicKey,
		CreatedAt: now,
		ExpiresAt: now.Add(15 * time.Minute),
	}
	f.pending[pd.ID] = pd
	f.mu.Unlock()
	writeJSON(w, 201, pd)
}

func (f *fakeLinkServer) handleDevicePoll(w http.ResponseWriter, _ *http.Request, pendingID string) {
	f.mu.Lock()
	pd, ok := f.pending[pendingID]
	f.mu.Unlock()
	if !ok {
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	writeJSON(w, 200, pd)
}

func (f *fakeLinkServer) handleDeviceApprove(w http.ResponseWriter, r *http.Request, sess link.Session) {
	raw, _ := io.ReadAll(r.Body)
	var req link.DeviceApproveRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad approve"}`, 400)
		return
	}
	f.mu.Lock()
	var found *link.PendingDevice
	for id, pd := range f.pending {
		if (req.PendingID != "" && id == req.PendingID) || (req.Code != "" && pd.Code == req.Code) {
			cp := pd
			found = &cp
			break
		}
	}
	if found == nil || found.AccountID != sess.AccountID {
		f.mu.Unlock()
		http.Error(w, `{"error":"forbidden"}`, 403)
		return
	}
	now := time.Now().UTC()
	devID := link.NewID()
	dev := link.Device{
		Versioned:  link.Current(),
		ID:         devID,
		AccountID:  found.AccountID,
		Name:       found.Name,
		PublicKey:  found.PublicKey,
		CreatedAt:  now,
		ApprovedBy: sess.DeviceID,
	}
	f.devices[devID] = dev
	found.ApprovedBy = sess.DeviceID
	found.ApprovedDeviceID = devID
	found.ApprovedAt = &now
	f.pending[found.ID] = *found
	f.mu.Unlock()
	writeJSON(w, 201, dev)
}

func (f *fakeLinkServer) handleChallenge(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var req link.ChallengeRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad challenge"}`, 400)
		return
	}
	f.mu.Lock()
	d, ok := f.devices[req.DeviceID]
	if !ok || d.RevokedAt != nil {
		f.mu.Unlock()
		http.Error(w, `{"error":"unauthorized"}`, 401)
		return
	}
	nonce := make([]byte, link.ChallengeNonceSize)
	copy(nonce, []byte(link.NewID()+link.NewID()))
	ch := link.Challenge{
		Versioned: link.Current(),
		Nonce:     nonce,
		Host:      r.Host,
		DeviceID:  req.DeviceID,
		IssuedAt:  time.Now().UTC(),
	}
	f.challenges[req.DeviceID] = ch
	f.mu.Unlock()
	writeJSON(w, 200, ch)
}

func (f *fakeLinkServer) handleSignIn(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var req link.SignIn
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad signin"}`, 400)
		return
	}
	f.mu.Lock()
	ch, ok := f.challenges[req.DeviceID]
	delete(f.challenges, req.DeviceID)
	d, dok := f.devices[req.DeviceID]
	if !ok || !dok || d.RevokedAt != nil || !ed25519.Verify(d.PublicKey, link.ChallengeMessage(ch), req.Signature) {
		f.mu.Unlock()
		http.Error(w, `{"error":"unauthorized"}`, 401)
		return
	}
	tok := "sess_" + link.NewID()
	sess := link.Session{
		Versioned: link.Current(),
		Token:     tok,
		DeviceID:  d.ID,
		AccountID: d.AccountID,
		ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
	}
	f.sessions[tok] = sess
	f.mu.Unlock()
	writeJSON(w, 200, sess)
}

func (f *fakeLinkServer) handleContactAdd(w http.ResponseWriter, r *http.Request, sess link.Session) {
	raw, _ := io.ReadAll(r.Body)
	var req link.ContactRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad contact"}`, 400)
		return
	}
	f.mu.Lock()
	peer := req.Peer
	if peer == "" && req.Email != "" {
		norm := link.NormalizeEmail(req.Email)
		for aid, em := range f.accountEmails {
			if em == norm {
				peer = aid
				break
			}
		}
	}
	if _, ok := f.accounts[peer]; !ok {
		f.mu.Unlock()
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	if f.contacts[sess.AccountID] == nil {
		f.contacts[sess.AccountID] = map[string]link.Contact{}
	}
	c := link.Contact{Versioned: link.Current(), Owner: sess.AccountID, Peer: peer, AddedAt: time.Now().UTC()}
	f.contacts[sess.AccountID][peer] = c
	paired := f.contacts[peer] != nil && f.contacts[peer][sess.AccountID].Owner == peer
	st := link.ContactStatus{
		Versioned: link.Current(),
		Contact:   c,
		Paired:    paired,
		Email:     f.accountEmails[peer],
		Name:      f.accounts[peer].Name,
	}
	f.mu.Unlock()
	writeJSON(w, 201, st)
}

func (f *fakeLinkServer) handleContactsList(w http.ResponseWriter, sess link.Session) {
	f.mu.Lock()
	var list []link.ContactStatus
	for peer, c := range f.contacts[sess.AccountID] {
		paired := f.contacts[peer] != nil && f.contacts[peer][sess.AccountID].Owner == peer
		list = append(list, link.ContactStatus{
			Versioned: link.Current(),
			Contact:   c,
			Paired:    paired,
			Email:     f.accountEmails[peer],
			Name:      f.accounts[peer].Name,
		})
	}
	f.mu.Unlock()
	writeJSON(w, 200, link.ContactList{Versioned: link.Current(), Contacts: list})
}

func (f *fakeLinkServer) handleContactPostcodes(w http.ResponseWriter, sess link.Session, peer string) {
	f.mu.Lock()
	var shared []link.SharedPostcode
	for id, pc := range f.postcodes {
		if pc.AccountID == peer && f.pcAccess[id][sess.AccountID] {
			shared = append(shared, link.SharedPostcode{ID: pc.ID, Label: pc.Label})
		}
	}
	f.mu.Unlock()
	writeJSON(w, 200, link.SharedPostcodeList{Versioned: link.Current(), Owner: peer, Postcodes: shared})
}

func (f *fakeLinkServer) handlePostcodeCreate(w http.ResponseWriter, r *http.Request, sess link.Session) {
	raw, _ := io.ReadAll(r.Body)
	var req link.PostcodeCreateRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad postcode"}`, 400)
		return
	}
	f.mu.Lock()
	if req.Upstream != "" {
		for _, pc := range f.postcodes {
			if pc.AccountID == sess.AccountID && pc.Upstream == req.Upstream {
				f.mu.Unlock()
				writeJSON(w, 409, pc)
				return
			}
		}
	}
	pc := link.Postcode{
		Versioned:  link.Current(),
		ID:         link.NewPostcode(),
		AccountID:  sess.AccountID,
		Label:      req.Label,
		Upstream:   req.Upstream,
		CreatedAt:  time.Now().UTC(),
		SharedWith: []string{},
	}
	f.postcodes[pc.ID] = pc
	f.pcAccess[pc.ID] = map[string]bool{}
	f.mu.Unlock()
	writeJSON(w, 201, pc)
}

func (f *fakeLinkServer) handlePostcodesList(w http.ResponseWriter, sess link.Session) {
	f.mu.Lock()
	var list []link.Postcode
	for _, pc := range f.postcodes {
		if pc.AccountID == sess.AccountID {
			cp := pc
			cp.SharedWith = nil
			for peer := range f.pcAccess[pc.ID] {
				cp.SharedWith = append(cp.SharedWith, peer)
			}
			list = append(list, cp)
		}
	}
	f.mu.Unlock()
	writeJSON(w, 200, link.PostcodeList{Versioned: link.Current(), Postcodes: list})
}

func (f *fakeLinkServer) handlePostcodeAccess(w http.ResponseWriter, r *http.Request, sess link.Session, pcID, peer string) {
	f.mu.Lock()
	pc, ok := f.postcodes[pcID]
	if !ok || pc.AccountID != sess.AccountID {
		f.mu.Unlock()
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	if r.Method == http.MethodPut {
		paired := f.contacts[sess.AccountID][peer].Peer == peer && f.contacts[peer][sess.AccountID].Peer == sess.AccountID
		if !paired {
			f.mu.Unlock()
			http.Error(w, `{"error":"not paired"}`, 403)
			return
		}
		f.pcAccess[pcID][peer] = true
		f.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	if r.Method == http.MethodDelete {
		if !f.pcAccess[pcID][peer] {
			f.mu.Unlock()
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		delete(f.pcAccess[pcID], peer)
		f.mu.Unlock()
		w.WriteHeader(204)
		return
	}
	f.mu.Unlock()
	w.WriteHeader(405)
}

func (f *fakeLinkServer) handleGrantCreate(w http.ResponseWriter, r *http.Request, sess link.Session) {
	raw, _ := io.ReadAll(r.Body)
	var req link.GrantCreateRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad grant"}`, 400)
		return
	}
	tok := "slk_" + link.NewID() + link.NewID()
	g := link.Grant{
		Versioned: link.Current(),
		ID:        link.NewID(),
		AccountID: sess.AccountID,
		Label:     req.Label,
		TokenHash: link.HashContent([]byte(tok)),
		CreatedAt: time.Now().UTC(),
		ExpiresAt: req.ExpiresAt,
	}
	f.mu.Lock()
	f.grants[g.ID] = g
	f.mu.Unlock()
	writeJSON(w, 201, link.GrantCreateResponse{Versioned: link.Current(), Grant: g, Token: tok})
}

func (f *fakeLinkServer) handleGrantsList(w http.ResponseWriter, sess link.Session) {
	f.mu.Lock()
	var list []link.Grant
	for _, g := range f.grants {
		if g.AccountID == sess.AccountID {
			list = append(list, g)
		}
	}
	f.mu.Unlock()
	writeJSON(w, 200, link.GrantList{Versioned: link.Current(), Grants: list})
}

func (f *fakeLinkServer) handleGrantRotate(w http.ResponseWriter, r *http.Request, sess link.Session, gid string) {
	raw, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	g, ok := f.grants[gid]
	if !ok {
		f.mu.Unlock()
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	if g.AccountID != sess.AccountID {
		f.mu.Unlock()
		http.Error(w, `{"error":"forbidden"}`, 403)
		return
	}
	if g.RevokedAt != nil || !time.Now().Before(g.ExpiresAt) {
		f.mu.Unlock()
		http.Error(w, `{"error":"conflict"}`, 409)
		return
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		var req link.GrantRotateRequest
		if err := link.Decode(raw, &req); err != nil {
			f.mu.Unlock()
			http.Error(w, `{"error":"bad rotate"}`, 400)
			return
		}
		if req.ExpiresAt != nil {
			g.ExpiresAt = *req.ExpiresAt
		}
	}
	tok := "slk_" + link.NewID() + link.NewID()
	g.TokenHash = link.HashContent([]byte(tok))
	f.grants[gid] = g
	f.mu.Unlock()
	writeJSON(w, 200, link.GrantCreateResponse{Versioned: link.Current(), Grant: g, Token: tok})
}

func (f *fakeLinkServer) handleMailSend(w http.ResponseWriter, r *http.Request, sess link.Session) {
	hdrRaw := r.Header.Get("X-Link-Mail-Header")
	var hdr link.MailHeader
	if err := link.Decode([]byte(hdrRaw), &hdr); err != nil {
		http.Error(w, `{"error":"bad header"}`, 400)
		return
	}
	payload, _ := io.ReadAll(r.Body)
	if int64(len(payload)) != hdr.PayloadSize || link.HashContent(payload) != hdr.PayloadHash {
		http.Error(w, `{"error":"hash mismatch"}`, 400)
		return
	}
	f.mu.Lock()
	if hdr.ToPostcode != "" && hdr.To != sess.AccountID {
		if !f.pcAccess[hdr.ToPostcode][sess.AccountID] {
			f.mu.Unlock()
			http.Error(w, `{"error":"forbidden"}`, 403)
			return
		}
	}
	fm := &fakeMail{
		hdr:         hdr,
		payload:     payload,
		handedTo:    map[string]bool{},
		ackedBy:     map[string]bool{},
		origFromAcc: hdr.From,
		origFromPC:  hdr.FromPostcode,
		origToPC:    hdr.ToPostcode,
		origToGrant: hdr.ToGrant,
	}
	f.mails[hdr.ID] = fm
	if hdr.ToPostcode != "" {
		f.deliverLocked(fm)
	}
	f.mu.Unlock()
	writeJSON(w, 201, hdr)
}

func (f *fakeLinkServer) deliverLocked(fm *fakeMail) {
	if fm.delivered || fm.deleted || fm.hdr.ToPostcode == "" {
		return
	}
	frameBytes, err := link.Encode(link.MailboxFrame{Versioned: link.Current(), Type: link.FrameMail, Mail: &fm.hdr})
	if err != nil {
		return
	}
	for devID, ws := range f.sockets {
		if ws.accountID == fm.hdr.To && slices.Contains(ws.postcodes, fm.hdr.ToPostcode) {
			fm.handedTo[devID] = true
			ws.sendText(frameBytes)
		}
	}
}

func (f *fakeLinkServer) handleAckLocked(deviceID, mailID string) {
	fm, ok := f.mails[mailID]
	if !ok {
		return
	}
	first := !fm.delivered
	fm.delivered = true
	fm.ackedBy[deviceID] = true
	allDone := true
	for devID := range fm.handedTo {
		if _, online := f.sockets[devID]; online && !fm.ackedBy[devID] {
			allDone = false
			break
		}
	}
	if allDone {
		fm.deleted = true
	}
	if first && fm.hdr.Kind == link.MailLetter && fm.origFromPC != "" && fm.origToPC != "" {
		f.emitReceiptLocked(fm, link.ReceiptDelivered)
	}
}

func (f *fakeLinkServer) handleReadLocked(mailID string) {
	fm, ok := f.mails[mailID]
	if !ok || fm.read {
		return
	}
	fm.read = true
	if fm.hdr.Kind == link.MailLetter && fm.origFromPC != "" && fm.origToPC != "" {
		f.emitReceiptLocked(fm, link.ReceiptRead)
	}
}

func (f *fakeLinkServer) emitReceiptLocked(orig *fakeMail, kind link.ReceiptKind) {
	rec := link.Receipt{Versioned: link.Current(), MailID: orig.hdr.ID, Kind: kind, At: time.Now().UTC()}
	payload, _ := link.Encode(rec)
	rhdr := link.MailHeader{
		Versioned:    link.Current(),
		ID:           link.NewID(),
		From:         orig.hdr.To,
		FromDevice:   orig.hdr.FromDevice,
		To:           orig.origFromAcc,
		Kind:         link.MailReceipt,
		CreatedAt:    time.Now().UTC(),
		PayloadSize:  int64(len(payload)),
		PayloadHash:  link.HashContent(payload),
		FromPostcode: orig.origToPC,
		ToPostcode:   orig.origFromPC,
	}
	rfm := &fakeMail{
		hdr:      rhdr,
		payload:  payload,
		handedTo: map[string]bool{},
		ackedBy:  map[string]bool{},
	}
	f.mails[rhdr.ID] = rfm
	f.deliverLocked(rfm)
}

func (f *fakeLinkServer) handleObjectCreate(w http.ResponseWriter, r *http.Request, sess link.Session) {
	raw, _ := io.ReadAll(r.Body)
	var req link.ObjectCreateRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad object"}`, 400)
		return
	}
	obj := link.Object{
		Versioned: link.Current(),
		ID:        link.NewID(),
		AccountID: sess.AccountID,
		Name:      req.Name,
		Origin:    req.Origin,
		CreatedAt: time.Now().UTC(),
		Latest:    0,
	}
	f.mu.Lock()
	f.objects[obj.ID] = obj
	f.mu.Unlock()
	writeJSON(w, 201, obj)
}

func (f *fakeLinkServer) handleObjectsList(w http.ResponseWriter, sess link.Session) {
	f.mu.Lock()
	var list []link.Object
	for _, o := range f.objects {
		if o.AccountID == sess.AccountID {
			list = append(list, o)
		}
	}
	f.mu.Unlock()
	writeJSON(w, 200, link.ObjectList{Versioned: link.Current(), Objects: list})
}

func (f *fakeLinkServer) handleObjectsMissing(w http.ResponseWriter, r *http.Request, sess link.Session) {
	raw, _ := io.ReadAll(r.Body)
	var req link.MissingFilesRequest
	if err := link.Decode(raw, &req); err != nil {
		http.Error(w, `{"error":"bad missing"}`, 400)
		return
	}
	f.mu.Lock()
	seen := map[string]bool{}
	var missing []string
	for _, fe := range req.Files {
		if fe.Size > link.MaxObjectFileSize {
			f.mu.Unlock()
			http.Error(w, `{"error":"oversize"}`, 413)
			return
		}
		if _, ok := f.blobs[sess.AccountID+"/"+fe.Hash]; !ok && !seen[fe.Hash] {
			seen[fe.Hash] = true
			missing = append(missing, fe.Hash)
		}
	}
	f.mu.Unlock()
	slices.Sort(missing)
	writeJSON(w, 200, link.MissingFilesResponse{Versioned: link.Current(), Missing: missing})
}

func (f *fakeLinkServer) handleBlobPut(w http.ResponseWriter, r *http.Request, sess link.Session, hash string) {
	f.mu.Lock()
	hook := f.onBlobPut
	f.mu.Unlock()
	if hook != nil {
		if code, msg := hook(r, hash); code != 0 {
			http.Error(w, `{"error":"`+msg+`"}`, code)
			return
		}
	}
	raw, _ := io.ReadAll(r.Body)
	if link.HashContent(raw) != hash {
		http.Error(w, `{"error":"hash mismatch"}`, 400)
		return
	}
	f.mu.Lock()
	key := sess.AccountID + "/" + hash
	if _, exists := f.blobs[key]; exists {
		f.mu.Unlock()
		w.WriteHeader(409)
		return
	}
	f.blobs[key] = raw
	f.mu.Unlock()
	w.WriteHeader(201)
}

func (f *fakeLinkServer) handleVersionPush(w http.ResponseWriter, r *http.Request, sess link.Session, oid string) {
	raw, _ := io.ReadAll(r.Body)
	var ver link.ObjectVersion
	if err := link.Decode(raw, &ver); err != nil {
		http.Error(w, `{"error":"bad version"}`, 400)
		return
	}
	f.mu.Lock()
	obj, ok := f.objects[oid]
	if !ok || obj.AccountID != sess.AccountID {
		f.mu.Unlock()
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	if ver.Base != obj.Latest {
		latest := obj.Latest
		f.mu.Unlock()
		writeJSON(w, 409, link.ObjectPushConflict{Versioned: link.Current(), Latest: latest})
		return
	}
	for _, fe := range ver.Files {
		if _, ok := f.blobs[sess.AccountID+"/"+fe.Hash]; !ok {
			f.mu.Unlock()
			http.Error(w, `{"error":"missing blob"}`, 400)
			return
		}
	}
	obj.Latest = ver.Number
	f.objects[oid] = obj
	vers := append(f.versions[oid], ver)
	// Enforce 20-version retention limit.
	if len(vers) > link.ObjectVersionsKept {
		vers = vers[len(vers)-link.ObjectVersionsKept:]
	}
	f.versions[oid] = vers
	f.mu.Unlock()
	writeJSON(w, 201, ver)
}

func (f *fakeLinkServer) handleVersionGet(w http.ResponseWriter, sess link.Session, oid, verPart string) {
	f.mu.Lock()
	obj, ok := f.objects[oid]
	if !ok || obj.AccountID != sess.AccountID {
		f.mu.Unlock()
		http.Error(w, `{"error":"not found"}`, 404)
		return
	}
	vers := f.versions[oid]
	if verPart == "latest" {
		if len(vers) == 0 {
			f.mu.Unlock()
			http.Error(w, `{"error":"not found"}`, 404)
			return
		}
		v := vers[len(vers)-1]
		f.mu.Unlock()
		writeJSON(w, 200, v)
		return
	}
	num, err := strconv.Atoi(verPart)
	if err != nil {
		f.mu.Unlock()
		http.Error(w, `{"error":"bad number"}`, 400)
		return
	}
	for _, v := range vers {
		if v.Number == num {
			f.mu.Unlock()
			writeJSON(w, 200, v)
			return
		}
	}
	f.mu.Unlock()
	http.Error(w, `{"error":"pruned"}`, 404)
}

func (f *fakeLinkServer) handleWS(w http.ResponseWriter, r *http.Request, accID string) {
	sess, ok := f.auth(r)
	if !ok || sess.AccountID != accID {
		http.Error(w, `{"error":"unauthorized"}`, 401)
		return
	}
	key := r.Header.Get("Sec-WebSocket-Key")
	h := sha1.Sum([]byte(key + testWSGUID))
	accept := base64.StdEncoding.EncodeToString(h[:])
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "no hijack", 500)
		return
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer conn.Close()
	_, _ = io.WriteString(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n")
	_ = rw.Flush()

	ws := &fakeWSClient{accountID: sess.AccountID, deviceID: sess.DeviceID, conn: conn}
	f.mu.Lock()
	if old, exists := f.sockets[sess.DeviceID]; exists {
		_ = old.conn.Close()
	}
	f.sockets[sess.DeviceID] = ws
	f.mu.Unlock()

	defer func() {
		f.mu.Lock()
		if f.sockets[sess.DeviceID] == ws {
			delete(f.sockets, sess.DeviceID)
		}
		f.mu.Unlock()
	}()

	br := bufio.NewReader(rw)
	for {
		op, payload, err := readMaskedFrame(br)
		if err != nil {
			return
		}
		switch op {
		case 0x8:
			return
		case 0x9:
			ws.sendRaw(0xA, payload)
		case 0x1:
			var frame link.MailboxFrame
			if link.Decode(payload, &frame) != nil {
				continue
			}
			f.mu.Lock()
			switch frame.Type {
			case link.FrameServe:
				ws.postcodes = slices.Clone(frame.Postcodes)
				resp, _ := link.Encode(link.MailboxFrame{Versioned: link.Current(), Type: link.FrameServing, Postcodes: ws.postcodes})
				ws.sendText(resp)
				for _, fm := range f.mails {
					if !fm.delivered && !fm.deleted && fm.hdr.To == ws.accountID && slices.Contains(ws.postcodes, fm.hdr.ToPostcode) {
						fm.handedTo[ws.deviceID] = true
						mbytes, _ := link.Encode(link.MailboxFrame{Versioned: link.Current(), Type: link.FrameMail, Mail: &fm.hdr})
						ws.sendText(mbytes)
					}
				}
			case link.FrameAck:
				f.handleAckLocked(ws.deviceID, frame.MailID)
			case link.FrameRead:
				f.handleReadLocked(frame.MailID)
			}
			f.mu.Unlock()
		}
	}
}

func (c *fakeWSClient) sendText(data []byte) { c.sendRaw(0x1, data) }

func (c *fakeWSClient) sendRaw(op byte, payload []byte) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	hdr := []byte{0x80 | op}
	n := len(payload)
	switch {
	case n <= 125:
		hdr = append(hdr, byte(n))
	case n <= 65535:
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	default:
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		hdr = append(hdr, 127)
		hdr = append(hdr, ext[:]...)
	}
	_, _ = c.conn.Write(hdr)
	_, _ = c.conn.Write(payload)
}

func readMaskedFrame(br *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	var mask [4]byte
	if masked {
		if _, err := io.ReadFull(br, mask[:]); err != nil {
			return 0, nil, err
		}
	}
	payload := make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(br, payload); err != nil {
			return 0, nil, err
		}
	}
	if masked {
		for i := range payload {
			payload[i] ^= mask[i%4]
		}
	}
	return op, payload, nil
}
