// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package link

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	wsGUID           = "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
	wsMaxFrameBytes  = 1 << 20 // 1 MiB for control/header JSON frames
	wsReadIdleLimit  = 90 * time.Second
	wsWriteDeadline  = 15 * time.Second
	wsMinBackoff     = time.Second
	wsMaxBackoff     = 60 * time.Second
	wsStableDuration = 30 * time.Second

	opCont  = 0x0
	opText  = 0x1
	opBin   = 0x2
	opClose = 0x8
	opPing  = 0x9
	opPong  = 0xA
)

// WSConn is a minimal RFC 6455 client WebSocket connection over net.Conn/tls.Conn.
type WSConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
	cmu  sync.Mutex
	dead bool
}

// DialWS performs an RFC 6455 HTTP Upgrade handshake to rawURL (ws:// or wss://) with Bearer auth.
func DialWS(ctx context.Context, rawURL, bearerToken string) (*WSConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("link: parsing ws url: %w", err)
	}
	host := u.Host
	if !strings.Contains(host, ":") {
		if u.Scheme == "wss" {
			host += ":443"
		} else {
			host += ":80"
		}
	}
	var dialer net.Dialer
	rawConn, err := dialer.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, fmt.Errorf("link: dialing %s: %w", host, err)
	}
	conn := rawConn
	if u.Scheme == "wss" {
		tlsConn := tls.Client(rawConn, &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12})
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			rawConn.Close()
			return nil, fmt.Errorf("link: tls handshake: %w", err)
		}
		conn = tlsConn
	}

	keyRaw := make([]byte, 16)
	if _, err := rand.Read(keyRaw); err != nil {
		conn.Close()
		return nil, fmt.Errorf("link: ws nonce: %w", err)
	}
	key := base64.StdEncoding.EncodeToString(keyRaw)

	path := u.RequestURI()
	if path == "" {
		path = "/"
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(ordinaryTimeout))
	}
	var req strings.Builder
	fmt.Fprintf(&req, "GET %s HTTP/1.1\r\n", path)
	fmt.Fprintf(&req, "Host: %s\r\n", u.Host)
	req.WriteString("Upgrade: websocket\r\n")
	req.WriteString("Connection: Upgrade\r\n")
	fmt.Fprintf(&req, "Sec-WebSocket-Key: %s\r\n", key)
	req.WriteString("Sec-WebSocket-Version: 13\r\n")
	if bearerToken != "" {
		fmt.Fprintf(&req, "Authorization: Bearer %s\r\n", bearerToken)
	}
	req.WriteString("\r\n")
	if _, err := io.WriteString(conn, req.String()); err != nil {
		conn.Close()
		return nil, fmt.Errorf("link: sending ws upgrade: %w", err)
	}

	br := bufio.NewReaderSize(conn, 8192)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("link: reading ws upgrade response: %w", err)
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		apiErr := parseAPIError(resp)
		resp.Body.Close()
		conn.Close()
		return nil, apiErr
	}
	h := sha1.Sum([]byte(key + wsGUID))
	wantAccept := base64.StdEncoding.EncodeToString(h[:])
	if resp.Header.Get("Sec-WebSocket-Accept") != wantAccept {
		conn.Close()
		return nil, errors.New("link: invalid Sec-WebSocket-Accept")
	}
	_ = conn.SetDeadline(time.Time{})
	return &WSConn{conn: conn, br: br}, nil
}

// ReadText reads the next complete text message, automatically replying to Ping frames with Pong.
func (w *WSConn) ReadText(readTimeout time.Duration) ([]byte, error) {
	if readTimeout <= 0 {
		readTimeout = wsReadIdleLimit
	}
	var msg []byte
	inMessage := false
	for {
		_ = w.conn.SetReadDeadline(time.Now().Add(readTimeout))
		fin, op, payload, err := w.readRawFrame()
		if err != nil {
			return nil, err
		}
		switch op {
		case opPing:
			if err := w.writeRawFrame(opPong, payload); err != nil {
				return nil, err
			}
			continue
		case opPong:
			continue
		case opClose:
			_ = w.writeRawFrame(opClose, nil)
			return nil, io.EOF
		case opText:
			if inMessage {
				return nil, errors.New("link: unexpected nested text frame")
			}
			msg = append(msg[:0], payload...)
			inMessage = !fin
			if fin {
				return msg, nil
			}
		case opCont:
			if !inMessage {
				return nil, errors.New("link: unexpected continuation frame")
			}
			if len(msg)+len(payload) > wsMaxFrameBytes {
				return nil, errors.New("link: ws message exceeds limit")
			}
			msg = append(msg, payload...)
			if fin {
				return msg, nil
			}
		default:
			return nil, fmt.Errorf("link: unsupported ws opcode %d", op)
		}
	}
}

func (w *WSConn) WriteText(data []byte) error {
	return w.writeRawFrame(opText, data)
}

func (w *WSConn) WritePing(payload []byte) error {
	return w.writeRawFrame(opPing, payload)
}

func (w *WSConn) Close() error {
	w.cmu.Lock()
	if w.dead {
		w.cmu.Unlock()
		return nil
	}
	w.dead = true
	w.cmu.Unlock()
	_ = w.writeRawFrame(opClose, nil)
	return w.conn.Close()
}

func (w *WSConn) readRawFrame() (fin bool, op byte, payload []byte, err error) {
	var hdr [2]byte
	if _, err := io.ReadFull(w.br, hdr[:]); err != nil {
		return false, 0, nil, err
	}
	fin = hdr[0]&0x80 != 0
	op = hdr[0] & 0x0F
	masked := hdr[1]&0x80 != 0
	length := uint64(hdr[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(w.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = uint64(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(w.br, ext[:]); err != nil {
			return false, 0, nil, err
		}
		length = binary.BigEndian.Uint64(ext[:])
	}
	if length > wsMaxFrameBytes {
		return false, 0, nil, errors.New("link: ws frame exceeds limit")
	}
	var maskKey [4]byte
	if masked {
		if _, err := io.ReadFull(w.br, maskKey[:]); err != nil {
			return false, 0, nil, err
		}
	}
	payload = make([]byte, length)
	if length > 0 {
		if _, err := io.ReadFull(w.br, payload); err != nil {
			return false, 0, nil, err
		}
	}
	if masked {
		for i := range payload {
			payload[i] ^= maskKey[i%4]
		}
	}
	return fin, op, payload, nil
}

func (w *WSConn) writeRawFrame(op byte, payload []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	_ = w.conn.SetWriteDeadline(time.Now().Add(wsWriteDeadline))

	var maskKey [4]byte
	if _, err := rand.Read(maskKey[:]); err != nil {
		return err
	}
	n := len(payload)
	hdr := make([]byte, 0, 14)
	hdr = append(hdr, 0x80|op)
	switch {
	case n <= 125:
		hdr = append(hdr, 0x80|byte(n))
	case n <= 65535:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		hdr = append(hdr, 0x80|127)
		hdr = append(hdr, ext[:]...)
	}
	hdr = append(hdr, maskKey[:]...)
	masked := make([]byte, n)
	for i := range payload {
		masked[i] = payload[i] ^ maskKey[i%4]
	}
	if _, err := w.conn.Write(hdr); err != nil {
		return err
	}
	if n > 0 {
		if _, err := w.conn.Write(masked); err != nil {
			return err
		}
	}
	return nil
}

// MailboxWSURL converts an http(s) Link base URL into the account's mailbox WebSocket URL.
func MailboxWSURL(baseURL, accountID string) (string, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil {
		return "", fmt.Errorf("link: parsing base url: %w", err)
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	case "wss", "ws":
	default:
		return "", fmt.Errorf("link: unsupported url scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/" + accountID + "/mailbox"
	return u.String(), nil
}

// MailboxSocket maintains one persistent WebSocket to /<account-id>/mailbox with
// backoff reconnect and an immediate wake trigger.
type MailboxSocket struct {
	Client       *Client
	AccountID    string
	ReadTimeout  time.Duration
	MinBackoff   time.Duration
	MaxBackoff   time.Duration
	OnConnected  func()
	OnDisconnect func(err error)
	OnFrame      func(MailboxFrame)

	wakeCh chan struct{}
	mu     sync.Mutex
	active *WSConn
}

func NewMailboxSocket(client *Client, accountID string) *MailboxSocket {
	return &MailboxSocket{
		Client:      client,
		AccountID:   accountID,
		ReadTimeout: wsReadIdleLimit,
		MinBackoff:  wsMinBackoff,
		MaxBackoff:  wsMaxBackoff,
		wakeCh:      make(chan struct{}, 1),
	}
}

// ReconnectNow wakes a sleeping backoff or drops the active socket to reconnect immediately.
func (m *MailboxSocket) ReconnectNow() {
	m.mu.Lock()
	conn := m.active
	m.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
	select {
	case m.wakeCh <- struct{}{}:
	default:
	}
}

// SendFrame encodes and writes a MailboxFrame if the socket is currently connected.
func (m *MailboxSocket) SendFrame(f MailboxFrame) error {
	f.Versioned = Current()
	raw, err := Encode(f)
	if err != nil {
		return err
	}
	m.mu.Lock()
	conn := m.active
	m.mu.Unlock()
	if conn == nil {
		return errors.New("link: mailbox socket is not connected")
	}
	return conn.WriteText(raw)
}

// Run loops until ctx is cancelled, maintaining the WebSocket with exponential backoff.
func (m *MailboxSocket) Run(ctx context.Context) {
	backoff := m.MinBackoff
	if backoff <= 0 {
		backoff = wsMinBackoff
	}
	maxBackoff := m.MaxBackoff
	if maxBackoff <= 0 {
		maxBackoff = wsMaxBackoff
	}

	for {
		if ctx.Err() != nil {
			return
		}
		connectedAt := time.Now()
		err := m.runOnce(ctx)
		if m.OnDisconnect != nil {
			m.OnDisconnect(err)
		}
		if ctx.Err() != nil {
			return
		}
		if time.Since(connectedAt) >= wsStableDuration {
			backoff = m.MinBackoff
		}
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-m.wakeCh:
			timer.Stop()
			backoff = m.MinBackoff
		case <-timer.C:
			backoff = min(backoff*2, maxBackoff)
		}
	}
}

func (m *MailboxSocket) runOnce(ctx context.Context) error {
	token, err := m.Client.EnsureSession(ctx, false)
	if err != nil {
		return err
	}
	wsURL, err := MailboxWSURL(m.Client.BaseURL(), m.AccountID)
	if err != nil {
		return err
	}
	conn, err := DialWS(ctx, wsURL, token)
	if err != nil && IsStatus(err, http.StatusUnauthorized) {
		token, err = m.Client.EnsureSession(ctx, true)
		if err != nil {
			return err
		}
		conn, err = DialWS(ctx, wsURL, token)
	}
	if err != nil {
		return err
	}

	m.mu.Lock()
	m.active = conn
	m.mu.Unlock()

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.Close()
		case <-done:
		}
	}()
	defer func() {
		close(done)
		m.mu.Lock()
		if m.active == conn {
			m.active = nil
		}
		m.mu.Unlock()
		_ = conn.Close()
	}()

	if m.OnConnected != nil {
		m.OnConnected()
	}

	for {
		raw, err := conn.ReadText(m.ReadTimeout)
		if err != nil {
			return err
		}
		var frame MailboxFrame
		if err := Decode(raw, &frame); err != nil {
			continue
		}
		if m.OnFrame != nil {
			m.OnFrame(frame)
		}
	}
}
