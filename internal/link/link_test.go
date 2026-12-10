// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package link

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWireValidatorsAndVersioning(t *testing.T) {
	id := NewID()
	if !ValidID(id) || len(id) != 16 {
		t.Fatalf("bad NewID: %q", id)
	}
	if ValidID("INVALID_ID_12345") || ValidID("short") {
		t.Fatal("invalid id accepted")
	}
	pc := NewPostcode()
	if !ValidPostcode(pc) || len(pc) != 8 {
		t.Fatalf("bad NewPostcode: %q", pc)
	}
	if ValidPostcode("ABCDEFGH") {
		t.Fatal("uppercase postcode accepted")
	}
	if !ValidApprovalCode("ABCD2345") || ValidApprovalCode("abcd2345") {
		t.Fatal("approval code check failed")
	}
	if err := ValidEmail("alice@example.com"); err != nil {
		t.Fatalf("valid email failed: %v", err)
	}
	if err := ValidEmail("not-an-email"); err == nil {
		t.Fatal("invalid email accepted")
	}
	if err := ValidPath("books/guide/intro.md"); err != nil {
		t.Fatalf("valid path failed: %v", err)
	}
	for _, bad := range []string{"", "/abs", "a/../b", `a\b`, "a//b", "a/./b"} {
		if err := ValidPath(bad); err == nil {
			t.Errorf("bad path %q accepted", bad)
		}
	}

	// Version check rejects v: 2.
	var acc Account
	if err := Decode([]byte(`{"v":2,"id":"`+id+`","name":"Alice","created_at":"2026-12-10T00:00:00Z"}`), &acc); err == nil {
		t.Fatal("expected unsupported version error for v:2")
	}
}

func TestIdentitySaveLoadAndChallengeSign(t *testing.T) {
	pub, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	ch := Challenge{
		Versioned: Current(),
		Nonce:     make([]byte, ChallengeNonceSize),
		Host:      "link.example.com",
		DeviceID:  NewID(),
		IssuedAt:  time.Date(2026, 12, 10, 9, 1, 2, 123000000, time.UTC),
	}
	sig, err := SignChallenge(priv, ch)
	if err != nil {
		t.Fatal(err)
	}
	if !ed25519.Verify(pub, ChallengeMessage(ch), sig) {
		t.Fatal("signature did not verify against canonical challenge message")
	}
	wantPrefix := "sankasten-link sign-in v1\nlink.example.com\n" + ch.DeviceID + "\n"
	if !strings.HasPrefix(string(ChallengeMessage(ch)), wantPrefix) {
		t.Fatalf("unexpected challenge message: %q", string(ChallengeMessage(ch)))
	}

	path := filepath.Join(t.TempDir(), "link.json")
	cfg := DeviceConfig{
		ServerURL:   "https://link.example.com",
		AccountID:   NewID(),
		AccountName: "Alice",
		DeviceID:    ch.DeviceID,
		DeviceName:  "workstation",
		PrivateKey:  priv,
	}
	if err := SaveDeviceConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("link.json mode = %o, want 0600", info.Mode().Perm())
		}
	}
	loaded, exists, err := LoadDeviceConfig(path)
	if err != nil || !exists || !loaded.Configured() || loaded.DeviceID != cfg.DeviceID {
		t.Fatalf("LoadDeviceConfig: exists=%v err=%v cfg=%+v", exists, err, loaded)
	}
}

func TestClientJoinSignInAutoRefreshAndDeviceFlow(t *testing.T) {
	accID := NewID()
	devID := NewID()
	pendingID := NewID()
	var registeredPub ed25519.PublicKey
	var lastChallenge Challenge
	var tokenCounter atomic.Int32
	var activeToken atomic.Value
	activeToken.Store("expired-initial")

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/join", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req JoinRequest
		if err := Decode(raw, &req); err != nil {
			http.Error(w, `{"error":"bad join"}`, 400)
			return
		}
		registeredPub = req.PublicKey
		resp := JoinResponse{
			Versioned: Current(),
			Account:   Account{Versioned: Current(), ID: accID, Name: "Alice", CreatedAt: time.Now().UTC()},
			Device:    Device{Versioned: Current(), ID: devID, AccountID: accID, Name: req.DeviceName, PublicKey: req.PublicKey, CreatedAt: time.Now().UTC()},
		}
		b, _ := Encode(resp)
		w.WriteHeader(http.StatusCreated)
		w.Write(b)
	})
	mux.HandleFunc("POST /v1/auth/challenge", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req ChallengeRequest
		if err := Decode(raw, &req); err != nil {
			http.Error(w, `{"error":"bad challenge"}`, 400)
			return
		}
		nonce := make([]byte, ChallengeNonceSize)
		nonce[0] = byte(tokenCounter.Add(1))
		lastChallenge = Challenge{
			Versioned: Current(),
			Nonce:     nonce,
			Host:      r.Host,
			DeviceID:  req.DeviceID,
			IssuedAt:  time.Now().UTC(),
		}
		b, _ := Encode(lastChallenge)
		w.Write(b)
	})
	mux.HandleFunc("POST /v1/auth/signin", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req SignIn
		if err := Decode(raw, &req); err != nil {
			http.Error(w, `{"error":"bad signin"}`, 400)
			return
		}
		if !ed25519.Verify(registeredPub, ChallengeMessage(lastChallenge), req.Signature) {
			http.Error(w, `{"error":"bad sig"}`, 401)
			return
		}
		tok := "sess_" + NewID()
		activeToken.Store(tok)
		sess := Session{
			Versioned: Current(),
			Token:     tok,
			DeviceID:  req.DeviceID,
			AccountID: accID,
			ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
		}
		b, _ := Encode(sess)
		w.Write(b)
	})
	mux.HandleFunc("GET /v1/me", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+activeToken.Load().(string) {
			http.Error(w, `{"error":"unauthorized"}`, 401)
			return
		}
		me := MeResponse{
			Versioned: Current(),
			Account:   Account{Versioned: Current(), ID: accID, Name: "Alice", CreatedAt: time.Now().UTC()},
			Device:    Device{Versioned: Current(), ID: devID, AccountID: accID, Name: "desk", PublicKey: registeredPub, CreatedAt: time.Now().UTC()},
		}
		b, _ := Encode(me)
		w.Write(b)
	})
	mux.HandleFunc("POST /v1/devices/request", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req DeviceAddRequest
		if err := Decode(raw, &req); err != nil {
			http.Error(w, `{"error":"bad"}`, 400)
			return
		}
		pd := PendingDevice{
			Versioned: Current(),
			ID:        pendingID,
			AccountID: req.AccountID,
			Code:      "ABCD2345",
			Name:      req.DeviceName,
			PublicKey: req.PublicKey,
			CreatedAt: time.Now().UTC(),
			ExpiresAt: time.Now().UTC().Add(15 * time.Minute),
		}
		b, _ := Encode(pd)
		w.WriteHeader(http.StatusCreated)
		w.Write(b)
	})

	ts := httptest.NewServer(mux)
	defer ts.Close()

	pub, priv, _ := GenerateKeyPair()
	cl := NewClient(ts.URL)
	ctx := context.Background()

	jr, err := cl.Join(ctx, NewID(), "desk", pub)
	if err != nil || jr.Account.ID != accID || jr.Device.ID != devID {
		t.Fatalf("Join: err=%v resp=%+v", err, jr)
	}

	var refreshed Session
	// Give client a stale token that will 401 on /v1/me and force automatic sign-in refresh.
	cl.SetCredentials(devID, priv, "stale-token", time.Now().Add(time.Hour), func(s Session) {
		refreshed = s
	})
	me, err := cl.Me(ctx)
	if err != nil || me.Account.ID != accID {
		t.Fatalf("Me with 401 retry: err=%v me=%+v", err, me)
	}
	if refreshed.Token == "" || refreshed.Token == "stale-token" {
		t.Fatalf("expected refreshed session callback, got %+v", refreshed)
	}

	// Device add request works unauthenticated.
	pub2, _, _ := GenerateKeyPair()
	pd, err := cl.RequestDeviceAdd(ctx, accID, "laptop", pub2)
	if err != nil || pd.Code != "ABCD2345" {
		t.Fatalf("RequestDeviceAdd: err=%v pd=%+v", err, pd)
	}
}

func TestMailboxWebSocketPingPongDropAndWakeReconnect(t *testing.T) {
	accID := NewID()
	devID := NewID()
	pc := NewPostcode()
	_, priv, _ := GenerateKeyPair()

	var connCount atomic.Int32
	var pongReceived atomic.Bool
	var mu sync.Mutex
	var dropFirst chan struct{}
	dropFirst = make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+accID+"/mailbox" {
			http.NotFound(w, r)
			return
		}
		key := r.Header.Get("Sec-WebSocket-Key")
		h := sha1.Sum([]byte(key + wsGUID))
		accept := base64.StdEncoding.EncodeToString(h[:])
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("no hijacker")
			return
		}
		conn, rw, err := hj.Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		io.WriteString(rw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: "+accept+"\r\n\r\n")
		rw.Flush()

		n := connCount.Add(1)
		// Send a Ping frame and expect a Pong frame back.
		writeServerFrame(conn, opPing, []byte("ping1"))

		br := bufio.NewReader(rw)
		var serveFrame *MailboxFrame
		for {
			op, payload, err := readClientFrame(br)
			if err != nil {
				return
			}
			switch op {
			case opPong:
				if string(payload) == "ping1" {
					pongReceived.Store(true)
				}
			case opText:
				var f MailboxFrame
				if Decode(payload, &f) == nil && f.Type == FrameServe {
					serveFrame = &f
				}
			case opClose:
				return
			}
			if serveFrame != nil && (n > 1 || pongReceived.Load()) {
				reply, _ := Encode(MailboxFrame{Versioned: Current(), Type: FrameServing, Postcodes: serveFrame.Postcodes})
				writeServerFrame(conn, opText, reply)
				serveFrame = nil
				if n == 1 {
					mu.Lock()
					ch := dropFirst
					mu.Unlock()
					<-ch
					return
				}
			}
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	cl.SetCredentials(devID, priv, "tok-test", time.Now().Add(time.Hour), nil)

	ms := NewMailboxSocket(cl, accID)
	ms.MinBackoff = 50 * time.Millisecond
	ms.MaxBackoff = 5 * time.Second

	servingCh := make(chan []string, 4)
	ms.OnConnected = func() {
		_ = ms.SendFrame(MailboxFrame{Type: FrameServe, Postcodes: []string{pc}})
	}
	ms.OnFrame = func(f MailboxFrame) {
		if f.Type == FrameServing {
			servingCh <- f.Postcodes
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		ms.Run(ctx)
		close(done)
	}()

	select {
	case pcs := <-servingCh:
		if len(pcs) != 1 || pcs[0] != pc {
			t.Fatalf("unexpected serving postcodes: %v", pcs)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for first serving frame")
	}

	if !pongReceived.Load() {
		t.Fatal("expected client to reply pong to server ping")
	}

	// Drop first connection and verify automatic reconnect.
	close(dropFirst)
	select {
	case <-servingCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for reconnect after drop")
	}
	if connCount.Load() < 2 {
		t.Fatalf("expected >= 2 connections, got %d", connCount.Load())
	}

	// Trigger immediate wake reconnect.
	ms.ReconnectNow()
	select {
	case <-servingCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for ReconnectNow")
	}
	if connCount.Load() < 3 {
		t.Fatalf("expected >= 3 connections after ReconnectNow, got %d", connCount.Load())
	}

	cancel()
	<-done
}

func TestClientDeleteDevice(t *testing.T) {
	revokedID := NewID()
	activeID := NewID()
	missingID := NewID()
	deleted := false

	mux := http.NewServeMux()
	mux.HandleFunc("DELETE /v1/devices/{id}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-del" {
			http.Error(w, `{"error":"unauthorized"}`, 401)
			return
		}
		switch r.PathValue("id") {
		case revokedID:
			deleted = true
			w.WriteHeader(http.StatusNoContent)
		case activeID:
			http.Error(w, `{"error":"device must be revoked before deletion"}`, http.StatusConflict)
		default:
			http.Error(w, `{"error":"device not found"}`, http.StatusNotFound)
		}
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()

	_, priv, _ := GenerateKeyPair()
	cl := NewClient(ts.URL)
	cl.SetCredentials(activeID, priv, "tok-del", time.Now().Add(time.Hour), nil)
	ctx := context.Background()

	if err := cl.DeleteDevice(ctx, activeID); !IsStatus(err, http.StatusConflict) {
		t.Fatalf("expected 409 for active device, got %v", err)
	}
	if err := cl.DeleteDevice(ctx, missingID); !IsStatus(err, http.StatusNotFound) {
		t.Fatalf("expected 404 for unknown device, got %v", err)
	}
	if err := cl.DeleteDevice(ctx, revokedID); err != nil {
		t.Fatalf("DeleteDevice(revoked): %v", err)
	}
	if !deleted {
		t.Fatal("expected DELETE handler to be called for revoked device")
	}
}

func TestClientConcurrentSessionRefreshAndBlobTimeout(t *testing.T) {
	accID := NewID()
	devID := NewID()
	pub, priv, _ := GenerateKeyPair()

	var signinCalls atomic.Int32
	var activeTok atomic.Value
	activeTok.Store("valid-after-refresh")
	var lastChallenge Challenge
	var chMu sync.Mutex
	hangRelease := make(chan struct{})

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/auth/challenge", func(w http.ResponseWriter, r *http.Request) {
		chMu.Lock()
		nonce := make([]byte, ChallengeNonceSize)
		nonce[0] = byte(signinCalls.Load() + 1)
		lastChallenge = Challenge{
			Versioned: Current(),
			Nonce:     nonce,
			Host:      r.Host,
			DeviceID:  devID,
			IssuedAt:  time.Now().UTC(),
		}
		b, _ := Encode(lastChallenge)
		chMu.Unlock()
		w.Write(b)
	})
	mux.HandleFunc("POST /v1/auth/signin", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var req SignIn
		if err := Decode(raw, &req); err != nil {
			http.Error(w, `{"error":"bad signin"}`, 400)
			return
		}
		chMu.Lock()
		ok := ed25519.Verify(pub, ChallengeMessage(lastChallenge), req.Signature)
		chMu.Unlock()
		if !ok {
			http.Error(w, `{"error":"bad sig"}`, 401)
			return
		}
		signinCalls.Add(1)
		tok := "sess_" + NewID()
		activeTok.Store(tok)
		b, _ := Encode(Session{
			Versioned: Current(),
			Token:     tok,
			DeviceID:  devID,
			AccountID: accID,
			ExpiresAt: time.Now().UTC().Add(24 * time.Hour),
		})
		w.Write(b)
	})
	mux.HandleFunc("PUT /v1/objects/blobs/{hash}", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+activeTok.Load().(string) {
			http.Error(w, `{"error":"unauthorized"}`, 401)
			return
		}
		if r.Header.Get("X-Link-File-Path") == "hang.txt" {
			select {
			case <-r.Context().Done():
				return
			case <-hangRelease:
				return
			case <-time.After(5 * time.Second):
			}
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	defer close(hangRelease)

	cl := NewClient(ts.URL)
	cl.SetCredentials(devID, priv, "stale-tok", time.Now().Add(time.Hour), nil)

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			data := []byte("blob-" + string(rune('a'+i)))
			errs <- cl.UploadBlob(context.Background(), HashContent(data), "f.txt", data)
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent UploadBlob failed: %v", err)
		}
	}
	if got := signinCalls.Load(); got != 1 {
		t.Fatalf("expected serialized session refresh (1 signin), got %d", got)
	}

	// Verify explicit per-request blob timeout fires quickly instead of hanging.
	cl.SetTransferTimeouts(120*time.Millisecond, 120*time.Millisecond)
	start := time.Now()
	data := []byte("hang-data")
	err := cl.UploadBlob(context.Background(), HashContent(data), "hang.txt", data)
	if err == nil {
		t.Fatal("expected timeout error on hanging blob upload")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("blob timeout took too long: %v", elapsed)
	}
}

func writeServerFrame(w io.Writer, op byte, payload []byte) {
	hdr := []byte{0x80 | op}
	n := len(payload)
	if n <= 125 {
		hdr = append(hdr, byte(n))
	} else {
		hdr = append(hdr, 126, byte(n>>8), byte(n))
	}
	_, _ = w.Write(hdr)
	_, _ = w.Write(payload)
}

func readClientFrame(br *bufio.Reader) (byte, []byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(br, hdr[:]); err != nil {
		return 0, nil, err
	}
	op := hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	if length == 126 {
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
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
