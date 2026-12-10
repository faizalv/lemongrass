// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package link

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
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
	ordinaryTimeout    = 30 * time.Second
	transferTimeout    = 10 * time.Minute
	blobRequestTimeout = 2 * time.Minute
	manifestTimeout    = 2 * time.Minute
	responseHeaderWait = 45 * time.Second
	sessionRefreshGap  = 5 * time.Minute
	maxErrorBody       = 4096
	maxDrainBody       = 64 * 1024
)

// APIError is returned when the Link server answers with a non-2xx HTTP status.
type APIError struct {
	Status  int
	Message string
	Body    []byte
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("link: http %d: %s", e.Status, e.Message)
	}
	return fmt.Sprintf("link: http %d", e.Status)
}

func IsStatus(err error, status int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == status
}

// Client speaks the Sankasten Link HTTP protocol (v: 1) with automatic 24h session refresh.
type Client struct {
	baseURL         string
	transport       *http.Transport
	ordinaryClient  *http.Client
	transferClient  *http.Client
	blobTimeout     time.Duration
	manifestTimeout time.Duration
	now             func() time.Time

	refreshMu    sync.Mutex
	mu           sync.Mutex
	deviceID     string
	privKey      ed25519.PrivateKey
	sessionToken string
	sessionExp   time.Time
	onSession    func(Session)
}

func newHTTPTransport() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{
		Timeout:   15 * time.Second,
		KeepAlive: 30 * time.Second,
	}).DialContext
	tr.TLSHandshakeTimeout = 15 * time.Second
	tr.ResponseHeaderTimeout = responseHeaderWait
	tr.IdleConnTimeout = 90 * time.Second
	tr.MaxIdleConns = 32
	tr.MaxIdleConnsPerHost = 16
	tr.ForceAttemptHTTP2 = true
	return tr
}

func NewClient(baseURL string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultServerURL
	}
	tr := newHTTPTransport()
	return &Client{
		baseURL:         strings.TrimRight(baseURL, "/"),
		transport:       tr,
		ordinaryClient:  &http.Client{Transport: tr, Timeout: ordinaryTimeout},
		transferClient:  &http.Client{Transport: tr, Timeout: transferTimeout},
		blobTimeout:     blobRequestTimeout,
		manifestTimeout: manifestTimeout,
		now:             time.Now,
	}
}

// SetTransferTimeouts overrides per-blob and response-header timeouts (primarily for tests).
func (c *Client) SetTransferTimeouts(blobTimeout, responseHeaderTimeout time.Duration) {
	c.mu.Lock()
	if blobTimeout > 0 {
		c.blobTimeout = blobTimeout
		c.manifestTimeout = blobTimeout
	}
	if responseHeaderTimeout > 0 && c.transport != nil {
		c.transport.ResponseHeaderTimeout = responseHeaderTimeout
	}
	c.mu.Unlock()
}

func (c *Client) BaseURL() string { return c.baseURL }

func (c *Client) SetCredentials(deviceID string, priv ed25519.PrivateKey, token string, expiresAt time.Time, onSession func(Session)) {
	c.mu.Lock()
	c.deviceID = deviceID
	c.privKey = priv
	c.sessionToken = token
	c.sessionExp = expiresAt
	c.onSession = onSession
	c.mu.Unlock()
}

func (c *Client) ClearCredentials() {
	c.mu.Lock()
	c.deviceID = ""
	c.privKey = nil
	c.sessionToken = ""
	c.sessionExp = time.Time{}
	c.mu.Unlock()
}

// EnsureSession guarantees a live bearer token, signing in via Ed25519 challenge if needed.
func (c *Client) EnsureSession(ctx context.Context, forceRefresh bool) (string, error) {
	return c.ensureSession(ctx, forceRefresh, "")
}

func (c *Client) ensureSession(ctx context.Context, forceRefresh bool, failedToken string) (string, error) {
	if !forceRefresh {
		c.mu.Lock()
		token := c.sessionToken
		exp := c.sessionExp
		now := c.now()
		c.mu.Unlock()
		if token != "" && now.Add(sessionRefreshGap).Before(exp) {
			return token, nil
		}
	}

	// Serialize refresh so concurrent blob workers share one challenge/signin round-trip.
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()

	c.mu.Lock()
	token := c.sessionToken
	exp := c.sessionExp
	devID := c.deviceID
	priv := c.privKey
	onSess := c.onSession
	now := c.now()
	c.mu.Unlock()

	stillFresh := token != "" && now.Add(sessionRefreshGap).Before(exp)
	if stillFresh && (!forceRefresh || (failedToken != "" && token != failedToken)) {
		return token, nil
	}
	if devID == "" || len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("link: device is not configured for sign-in")
	}
	ch, err := c.AuthChallenge(ctx, devID)
	if err != nil {
		return "", err
	}
	sig, err := SignChallenge(priv, ch)
	if err != nil {
		return "", err
	}
	sess, err := c.AuthSignIn(ctx, SignIn{
		Versioned: Current(),
		DeviceID:  devID,
		Nonce:     ch.Nonce,
		Signature: sig,
	})
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.sessionToken = sess.Token
	c.sessionExp = sess.ExpiresAt
	c.mu.Unlock()
	if onSess != nil {
		onSess(sess)
	}
	return sess.Token, nil
}

func (c *Client) Health(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/healthz", nil)
	if err != nil {
		return fmt.Errorf("link: building healthz request: %w", err)
	}
	resp, err := c.ordinaryClient.Do(req)
	if err != nil {
		return fmt.Errorf("link: healthz: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return parseAPIError(resp)
	}
	return nil
}

func (c *Client) Join(ctx context.Context, inviteCode, deviceName string, pub ed25519.PublicKey) (JoinResponse, error) {
	var out JoinResponse
	req := JoinRequest{Versioned: Current(), InviteCode: inviteCode, DeviceName: deviceName, PublicKey: pub}
	if err := c.doJSON(ctx, false, false, http.MethodPost, "/v1/join", req, &out); err != nil {
		return JoinResponse{}, err
	}
	return out, nil
}

func (c *Client) RequestDeviceAdd(ctx context.Context, accountID, deviceName string, pub ed25519.PublicKey) (PendingDevice, error) {
	var out PendingDevice
	req := DeviceAddRequest{Versioned: Current(), AccountID: accountID, DeviceName: deviceName, PublicKey: pub}
	if err := c.doJSON(ctx, false, false, http.MethodPost, "/v1/devices/request", req, &out); err != nil {
		return PendingDevice{}, err
	}
	return out, nil
}

func (c *Client) GetPendingDevice(ctx context.Context, pendingID string) (PendingDevice, error) {
	var out PendingDevice
	if err := c.doJSON(ctx, false, false, http.MethodGet, "/v1/devices/request/"+url.PathEscape(pendingID), nil, &out); err != nil {
		return PendingDevice{}, err
	}
	return out, nil
}

func (c *Client) AuthChallenge(ctx context.Context, deviceID string) (Challenge, error) {
	var out Challenge
	req := ChallengeRequest{Versioned: Current(), DeviceID: deviceID}
	if err := c.doJSON(ctx, false, false, http.MethodPost, "/v1/auth/challenge", req, &out); err != nil {
		return Challenge{}, err
	}
	return out, nil
}

func (c *Client) AuthSignIn(ctx context.Context, signIn SignIn) (Session, error) {
	var out Session
	if err := c.doJSON(ctx, false, false, http.MethodPost, "/v1/auth/signin", signIn, &out); err != nil {
		return Session{}, err
	}
	return out, nil
}

func (c *Client) Me(ctx context.Context) (MeResponse, error) {
	var out MeResponse
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/me", nil, &out); err != nil {
		return MeResponse{}, err
	}
	return out, nil
}

func (c *Client) ListDevices(ctx context.Context) ([]Device, error) {
	var out DeviceList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/devices", nil, &out); err != nil {
		return nil, err
	}
	return out.Devices, nil
}

func (c *Client) ListPendingDevices(ctx context.Context) ([]PendingDevice, error) {
	var out PendingDeviceList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/devices/pending", nil, &out); err != nil {
		return nil, err
	}
	return out.Pending, nil
}

func (c *Client) ApproveDevice(ctx context.Context, code, pendingID string) (Device, error) {
	var out Device
	req := DeviceApproveRequest{Versioned: Current(), Code: code, PendingID: pendingID}
	if err := c.doJSON(ctx, true, false, http.MethodPost, "/v1/devices/approve", req, &out); err != nil {
		return Device{}, err
	}
	return out, nil
}

func (c *Client) RevokeDevice(ctx context.Context, deviceID string) error {
	return c.doJSON(ctx, true, false, http.MethodPost, "/v1/devices/"+url.PathEscape(deviceID)+"/revoke", nil, nil)
}

func (c *Client) DeleteDevice(ctx context.Context, deviceID string) error {
	return c.doJSON(ctx, true, false, http.MethodDelete, "/v1/devices/"+url.PathEscape(deviceID), nil, nil)
}

func (c *Client) AddContact(ctx context.Context, peer, email string) (ContactStatus, error) {
	var out ContactStatus
	req := ContactRequest{Versioned: Current(), Peer: peer, Email: email}
	if err := c.doJSON(ctx, true, false, http.MethodPost, "/v1/contacts", req, &out); err != nil {
		return ContactStatus{}, err
	}
	return out, nil
}

func (c *Client) ListContacts(ctx context.Context) ([]ContactStatus, error) {
	var out ContactList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/contacts", nil, &out); err != nil {
		return nil, err
	}
	return out.Contacts, nil
}

func (c *Client) RemoveContact(ctx context.Context, peer string) error {
	return c.doJSON(ctx, true, false, http.MethodDelete, "/v1/contacts/"+url.PathEscape(peer), nil, nil)
}

func (c *Client) ListContactPostcodes(ctx context.Context, peer string) (SharedPostcodeList, error) {
	var out SharedPostcodeList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/contacts/"+url.PathEscape(peer)+"/postcodes", nil, &out); err != nil {
		return SharedPostcodeList{}, err
	}
	return out, nil
}

// CreatePostcode creates a postcode or returns the existing one when the server answers 409 for the same upstream.
func (c *Client) CreatePostcode(ctx context.Context, label, upstream string) (Postcode, bool, error) {
	var out Postcode
	req := PostcodeCreateRequest{Versioned: Current(), Label: label, Upstream: upstream}
	err := c.doJSON(ctx, true, false, http.MethodPost, "/v1/postcodes", req, &out)
	if err == nil {
		return out, true, nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict && len(apiErr.Body) > 0 {
		var existing Postcode
		if decErr := Decode(apiErr.Body, &existing); decErr == nil {
			return existing, false, nil
		}
	}
	return Postcode{}, false, err
}

func (c *Client) ListPostcodes(ctx context.Context) ([]Postcode, error) {
	var out PostcodeList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/postcodes", nil, &out); err != nil {
		return nil, err
	}
	return out.Postcodes, nil
}

func (c *Client) RenamePostcode(ctx context.Context, id, label string) (Postcode, error) {
	var out Postcode
	req := PostcodeLabelRequest{Versioned: Current(), Label: label}
	if err := c.doJSON(ctx, true, false, http.MethodPatch, "/v1/postcodes/"+url.PathEscape(id), req, &out); err != nil {
		return Postcode{}, err
	}
	return out, nil
}

func (c *Client) DeletePostcode(ctx context.Context, id string) error {
	return c.doJSON(ctx, true, false, http.MethodDelete, "/v1/postcodes/"+url.PathEscape(id), nil, nil)
}

func (c *Client) SharePostcode(ctx context.Context, postcodeID, peer string) error {
	return c.doJSON(ctx, true, false, http.MethodPut, "/v1/postcodes/"+url.PathEscape(postcodeID)+"/access/"+url.PathEscape(peer), nil, nil)
}

func (c *Client) RevokePostcodeAccess(ctx context.Context, postcodeID, peer string) error {
	return c.doJSON(ctx, true, false, http.MethodDelete, "/v1/postcodes/"+url.PathEscape(postcodeID)+"/access/"+url.PathEscape(peer), nil, nil)
}

func (c *Client) CreateGrant(ctx context.Context, label string, expiresAt time.Time) (GrantCreateResponse, error) {
	var out GrantCreateResponse
	req := GrantCreateRequest{Versioned: Current(), Label: label, ExpiresAt: expiresAt.UTC()}
	if err := c.doJSON(ctx, true, false, http.MethodPost, "/v1/grants", req, &out); err != nil {
		return GrantCreateResponse{}, err
	}
	return out, nil
}

func (c *Client) ListGrants(ctx context.Context) ([]Grant, error) {
	var out GrantList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/grants", nil, &out); err != nil {
		return nil, err
	}
	return out.Grants, nil
}

func (c *Client) RotateGrant(ctx context.Context, grantID string, expiresAt *time.Time) (GrantCreateResponse, error) {
	var out GrantCreateResponse
	var body Value
	if expiresAt != nil {
		t := expiresAt.UTC()
		body = GrantRotateRequest{Versioned: Current(), ExpiresAt: &t}
	}
	if err := c.doJSON(ctx, true, false, http.MethodPost, "/v1/grants/"+url.PathEscape(grantID)+"/rotate", body, &out); err != nil {
		return GrantCreateResponse{}, err
	}
	return out, nil
}

func (c *Client) RevokeGrant(ctx context.Context, grantID string) error {
	return c.doJSON(ctx, true, false, http.MethodPost, "/v1/grants/"+url.PathEscape(grantID)+"/revoke", nil, nil)
}

func (c *Client) SendMail(ctx context.Context, hdr MailHeader, payload []byte) (MailHeader, error) {
	hdr.Versioned = Current()
	hdrBytes, err := Encode(hdr)
	if err != nil {
		return MailHeader{}, err
	}
	var out MailHeader
	err = c.withAuthRetry(ctx, func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/mail", bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Link-Mail-Header", string(hdrBytes))
		req.Header.Set("Content-Type", "application/octet-stream")
		return c.transferClient.Do(req)
	}, func(resp *http.Response) error {
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		if err != nil {
			return fmt.Errorf("link: reading mail response: %w", err)
		}
		return Decode(raw, &out)
	})
	return out, err
}

func (c *Client) FetchMailPayload(ctx context.Context, mailID string) ([]byte, error) {
	var payload []byte
	err := c.withAuthRetry(ctx, func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/v1/mail/"+url.PathEscape(mailID)+"/payload", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return c.transferClient.Do(req)
	}, func(resp *http.Response) error {
		b, err := io.ReadAll(io.LimitReader(resp.Body, MaxMailSize+1))
		if err != nil {
			return fmt.Errorf("link: reading mail payload: %w", err)
		}
		if len(b) > MaxMailSize {
			return fmt.Errorf("link: mail payload exceeds %d bytes", MaxMailSize)
		}
		payload = b
		return nil
	})
	return payload, err
}

func (c *Client) AckMail(ctx context.Context, mailID string) error {
	return c.doJSON(ctx, true, false, http.MethodPost, "/v1/mail/"+url.PathEscape(mailID)+"/ack", nil, nil)
}

func (c *Client) ReadMail(ctx context.Context, mailID string) error {
	return c.doJSON(ctx, true, false, http.MethodPost, "/v1/mail/"+url.PathEscape(mailID)+"/read", nil, nil)
}

func (c *Client) CreateObject(ctx context.Context, name, origin string) (Object, error) {
	var out Object
	req := ObjectCreateRequest{Versioned: Current(), Name: name, Origin: origin}
	if err := c.doJSON(ctx, true, false, http.MethodPost, "/v1/objects", req, &out); err != nil {
		return Object{}, err
	}
	return out, nil
}

func (c *Client) ListObjects(ctx context.Context) ([]Object, error) {
	var out ObjectList
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/objects", nil, &out); err != nil {
		return nil, err
	}
	return out.Objects, nil
}

func (c *Client) GetObject(ctx context.Context, id string) (Object, error) {
	var out Object
	if err := c.doJSON(ctx, true, false, http.MethodGet, "/v1/objects/"+url.PathEscape(id), nil, &out); err != nil {
		return Object{}, err
	}
	return out, nil
}

func (c *Client) withBlobTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	c.mu.Lock()
	d := c.blobTimeout
	c.mu.Unlock()
	if d <= 0 {
		d = blobRequestTimeout
	}
	return context.WithTimeout(ctx, d)
}

func (c *Client) withManifestTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	c.mu.Lock()
	d := c.manifestTimeout
	c.mu.Unlock()
	if d <= 0 {
		d = manifestTimeout
	}
	return context.WithTimeout(ctx, d)
}

func (c *Client) MissingFiles(ctx context.Context, files []FileEntry) ([]string, error) {
	reqCtx, cancel := c.withManifestTimeout(ctx)
	defer cancel()
	var out MissingFilesResponse
	req := MissingFilesRequest{Versioned: Current(), Files: files}
	if err := c.doJSON(reqCtx, true, true, http.MethodPost, "/v1/objects/missing", req, &out); err != nil {
		return nil, err
	}
	return out.Missing, nil
}

// UploadBlob uploads raw file bytes under hash; 201 and 409 both succeed.
func (c *Client) UploadBlob(ctx context.Context, hash, relPath string, data []byte) error {
	reqCtx, cancel := c.withBlobTimeout(ctx)
	defer cancel()
	return c.withAuthRetry(reqCtx, func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPut, c.baseURL+"/v1/objects/blobs/"+url.PathEscape(hash), bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/octet-stream")
		if relPath != "" {
			req.Header.Set("X-Link-File-Path", relPath)
		}
		return c.transferClient.Do(req)
	}, func(resp *http.Response) error {
		return nil
	}, http.StatusConflict)
}

func (c *Client) DownloadBlob(ctx context.Context, hash string) ([]byte, error) {
	reqCtx, cancel := c.withBlobTimeout(ctx)
	defer cancel()
	var data []byte
	err := c.withAuthRetry(reqCtx, func(token string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, c.baseURL+"/v1/objects/blobs/"+url.PathEscape(hash), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		return c.transferClient.Do(req)
	}, func(resp *http.Response) error {
		b, err := io.ReadAll(io.LimitReader(resp.Body, MaxObjectFileSize+1))
		if err != nil {
			return fmt.Errorf("link: downloading blob %s: %w", hash, err)
		}
		if len(b) > MaxObjectFileSize {
			return fmt.Errorf("link: blob %s exceeds %d bytes", hash, MaxObjectFileSize)
		}
		if HashContent(b) != hash {
			return fmt.Errorf("link: blob %s hash mismatch", hash)
		}
		data = b
		return nil
	})
	return data, err
}

// PushVersion pushes a manifest version. On 409 Conflict it returns (ObjectVersion{}, latest, true, nil).
func (c *Client) PushVersion(ctx context.Context, ver ObjectVersion) (ObjectVersion, int, bool, error) {
	reqCtx, cancel := c.withManifestTimeout(ctx)
	defer cancel()
	ver.Versioned = Current()
	var out ObjectVersion
	err := c.doJSON(reqCtx, true, true, http.MethodPost, "/v1/objects/"+url.PathEscape(ver.ObjectID)+"/versions", ver, &out)
	if err == nil {
		return out, out.Number, false, nil
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict && len(apiErr.Body) > 0 {
		var conflict ObjectPushConflict
		if decErr := Decode(apiErr.Body, &conflict); decErr == nil {
			return ObjectVersion{}, conflict.Latest, true, nil
		}
	}
	return ObjectVersion{}, 0, false, err
}

func (c *Client) GetLatestVersion(ctx context.Context, objectID string) (ObjectVersion, error) {
	reqCtx, cancel := c.withManifestTimeout(ctx)
	defer cancel()
	var out ObjectVersion
	if err := c.doJSON(reqCtx, true, true, http.MethodGet, "/v1/objects/"+url.PathEscape(objectID)+"/versions/latest", nil, &out); err != nil {
		return ObjectVersion{}, err
	}
	return out, nil
}

func (c *Client) GetVersion(ctx context.Context, objectID string, number int) (ObjectVersion, error) {
	reqCtx, cancel := c.withManifestTimeout(ctx)
	defer cancel()
	var out ObjectVersion
	if err := c.doJSON(reqCtx, true, true, http.MethodGet, fmt.Sprintf("/v1/objects/%s/versions/%d", url.PathEscape(objectID), number), nil, &out); err != nil {
		return ObjectVersion{}, err
	}
	return out, nil
}

func (c *Client) doJSON(ctx context.Context, auth, transfer bool, method, path string, reqVal Value, out Value) error {
	var bodyBytes []byte
	if reqVal != nil {
		var err error
		bodyBytes, err = Encode(reqVal)
		if err != nil {
			return err
		}
	}
	hc := c.ordinaryClient
	maxResp := int64(64 * 1024)
	if transfer {
		hc = c.transferClient
		maxResp = MaxManifestBody
	}
	send := func(token string) (*http.Response, error) {
		var r io.Reader
		if bodyBytes != nil {
			r = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, r)
		if err != nil {
			return nil, err
		}
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		return hc.Do(req)
	}
	decode := func(resp *http.Response) error {
		if out == nil || resp.StatusCode == http.StatusNoContent {
			return nil
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResp+1))
		if err != nil {
			return fmt.Errorf("link: reading response for %s %s: %w", method, path, err)
		}
		if int64(len(raw)) > maxResp {
			return fmt.Errorf("link: response for %s %s exceeds limit", method, path)
		}
		return Decode(raw, out)
	}
	if !auth {
		resp, err := send("")
		if err != nil {
			return fmt.Errorf("link: %s %s: %w", method, path, err)
		}
		defer func() {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBody))
			resp.Body.Close()
		}()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return parseAPIError(resp)
		}
		return decode(resp)
	}
	return c.withAuthRetry(ctx, send, decode)
}

func (c *Client) withAuthRetry(ctx context.Context, send func(token string) (*http.Response, error), onOK func(*http.Response) error, extraOK ...int) error {
	var failedToken string
	for attempt := range 2 {
		token, err := c.ensureSession(ctx, attempt == 1, failedToken)
		if err != nil {
			return err
		}
		resp, err := send(token)
		if err != nil {
			return fmt.Errorf("link: request failed: %w", err)
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBody))
			resp.Body.Close()
			failedToken = token
			continue
		}
		ok := resp.StatusCode >= 200 && resp.StatusCode < 300
		if !ok {
			for _, code := range extraOK {
				if resp.StatusCode == code {
					ok = true
					break
				}
			}
		}
		if !ok {
			apiErr := parseAPIError(resp)
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBody))
			resp.Body.Close()
			return apiErr
		}
		err = onOK(resp)
		// Drain remaining bytes so net/http can return the connection to the keep-alive pool.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxDrainBody))
		resp.Body.Close()
		return err
	}
	return errors.New("link: unauthorized after session refresh")
}

func parseAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
	var msg struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &msg)
	return &APIError{
		Status:  resp.StatusCode,
		Message: msg.Error,
		Body:    body,
	}
}
