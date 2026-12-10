// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package link implements lemongrass's Sankasten Link client against the Link protocol agreement:
// wire types (v: 1), Ed25519 device identity, HTTPS API client, and mailbox WebSocket.
package link

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	FormatVersion      = 1
	MailRetention      = 30 * 24 * time.Hour
	MaxMailSize        = 25 << 20
	ObjectVersionsKept = 20
	AccountQuota       = 5 << 30
	MaxObjectFileSize  = 50 << 20
	MaxManifestBody    = 16 << 20
	MaxNameLength      = 100
	MaxPathLength      = 1024
	MaxUpstreamLength  = 512
	ChallengeNonceSize = 32
	MaxReaderReplySize = 48 * 1024
	MaxLetterParts     = 100
)

var (
	ErrUnsupportedVersion = errors.New("link: unsupported format version")
	ErrInvalid            = errors.New("link: invalid wire value")
)

var (
	idEncoding       = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)
	approvalEncoding = base32.NewEncoding("ABCDEFGHIJKLMNOPQRSTUVWXYZ234567").WithPadding(base32.NoPadding)
)

const (
	idBytes       = 10 // 80 bits -> 16 chars
	postcodeBytes = 5  // 40 bits -> 8 chars
	approvalBytes = 5  // 40 bits -> 8 chars
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

func NewID() string {
	b := make([]byte, idBytes)
	if _, err := rand.Read(b); err != nil {
		panic("link: no randomness: " + err.Error())
	}
	return idEncoding.EncodeToString(b)
}

func ValidID(s string) bool {
	if len(s) != idEncoding.EncodedLen(idBytes) {
		return false
	}
	b, err := idEncoding.DecodeString(s)
	return err == nil && len(b) == idBytes
}

func NewPostcode() string {
	b := make([]byte, postcodeBytes)
	if _, err := rand.Read(b); err != nil {
		panic("link: no randomness: " + err.Error())
	}
	return idEncoding.EncodeToString(b)
}

func ValidPostcode(s string) bool {
	if len(s) != idEncoding.EncodedLen(postcodeBytes) {
		return false
	}
	b, err := idEncoding.DecodeString(s)
	return err == nil && len(b) == postcodeBytes
}

func ValidApprovalCode(s string) bool {
	if len(s) != approvalEncoding.EncodedLen(approvalBytes) {
		return false
	}
	b, err := approvalEncoding.DecodeString(s)
	return err == nil && len(b) == approvalBytes
}

func HashContent(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func ValidHash(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func NormalizeEmail(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func ValidEmail(s string) error {
	if len(s) > 254 {
		return invalid("email is longer than 254 bytes")
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") || strings.ContainsAny(s, " \t\r\n") {
		return invalid("email %q is not an address", s)
	}
	return nil
}

func ValidPath(p string) error {
	if p == "" || len(p) > MaxPathLength {
		return invalid("path %q is empty or too long", p)
	}
	if strings.ContainsAny(p, "\\\x00") || strings.HasPrefix(p, "/") {
		return invalid("path %q is not a relative slash path", p)
	}
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return invalid("path %q has an empty, . or .. segment", p)
		}
	}
	return nil
}

func validName(field, s string) error {
	if strings.TrimSpace(s) == "" {
		return invalid("%s is empty", field)
	}
	if len(s) > MaxNameLength {
		return invalid("%s is longer than %d bytes", field, MaxNameLength)
	}
	return nil
}

func validIDField(field, s string) error {
	if !ValidID(s) {
		return invalid("%s %q is not an id", field, s)
	}
	return nil
}

func validPostcodeField(field, s string) error {
	if !ValidPostcode(s) {
		return invalid("%s %q is not a postcode", field, s)
	}
	return nil
}

func validUpstream(s string) error {
	if s == "" {
		return nil
	}
	if len(s) > MaxUpstreamLength {
		return invalid("upstream is longer than %d bytes", MaxUpstreamLength)
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return invalid("upstream %q contains whitespace", s)
	}
	return nil
}

// Value is a versioned wire type.
type Value interface {
	formatVersion() int
	Validate() error
}

// Versioned is embedded in every wire JSON value.
type Versioned struct {
	V int `json:"v"`
}

func (v Versioned) formatVersion() int { return v.V }

func Current() Versioned { return Versioned{V: FormatVersion} }

func Encode(v Value) ([]byte, error) {
	if fv := v.formatVersion(); fv != FormatVersion {
		return nil, fmt.Errorf("%w: encoding version %d", ErrUnsupportedVersion, fv)
	}
	if err := v.Validate(); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func Decode(data []byte, v Value) error {
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("link: decode: %w", err)
	}
	if fv := v.formatVersion(); fv < 1 || fv > FormatVersion {
		return fmt.Errorf("%w: %d", ErrUnsupportedVersion, fv)
	}
	return v.Validate()
}

type Account struct {
	Versioned
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

func (a Account) Validate() error {
	if err := validIDField("account id", a.ID); err != nil {
		return err
	}
	return validName("account name", a.Name)
}

type Device struct {
	Versioned
	ID         string            `json:"id"`
	AccountID  string            `json:"account_id"`
	Name       string            `json:"name"`
	PublicKey  ed25519.PublicKey `json:"public_key"`
	CreatedAt  time.Time         `json:"created_at"`
	ApprovedBy string            `json:"approved_by,omitempty"`
	RevokedAt  *time.Time        `json:"revoked_at,omitempty"`
}

func (d Device) Validate() error {
	if err := validIDField("device id", d.ID); err != nil {
		return err
	}
	if err := validIDField("account id", d.AccountID); err != nil {
		return err
	}
	if err := validName("device name", d.Name); err != nil {
		return err
	}
	if len(d.PublicKey) != ed25519.PublicKeySize {
		return invalid("device public key has %d bytes", len(d.PublicKey))
	}
	return nil
}

type JoinRequest struct {
	Versioned
	InviteCode string            `json:"invite_code"`
	DeviceName string            `json:"device_name"`
	PublicKey  ed25519.PublicKey `json:"public_key"`
}

func (r JoinRequest) Validate() error {
	if err := validIDField("invite code", r.InviteCode); err != nil {
		return err
	}
	if err := validName("device name", r.DeviceName); err != nil {
		return err
	}
	if len(r.PublicKey) != ed25519.PublicKeySize {
		return invalid("public key has %d bytes", len(r.PublicKey))
	}
	return nil
}

type JoinResponse struct {
	Versioned
	Account Account `json:"account"`
	Device  Device  `json:"device"`
}

func (r JoinResponse) Validate() error {
	if err := r.Account.Validate(); err != nil {
		return err
	}
	if err := r.Device.Validate(); err != nil {
		return err
	}
	if r.Device.AccountID != r.Account.ID {
		return invalid("device account mismatch")
	}
	return nil
}

type DeviceAddRequest struct {
	Versioned
	AccountID  string            `json:"account_id"`
	DeviceName string            `json:"device_name"`
	PublicKey  ed25519.PublicKey `json:"public_key"`
}

func (r DeviceAddRequest) Validate() error {
	if err := validIDField("account id", r.AccountID); err != nil {
		return err
	}
	if err := validName("device name", r.DeviceName); err != nil {
		return err
	}
	if len(r.PublicKey) != ed25519.PublicKeySize {
		return invalid("public key has %d bytes", len(r.PublicKey))
	}
	return nil
}

type PendingDevice struct {
	Versioned
	ID               string            `json:"id"`
	AccountID        string            `json:"account_id"`
	Code             string            `json:"code"`
	Name             string            `json:"name"`
	PublicKey        ed25519.PublicKey `json:"public_key"`
	CreatedAt        time.Time         `json:"created_at"`
	ExpiresAt        time.Time         `json:"expires_at"`
	ApprovedBy       string            `json:"approved_by,omitempty"`
	ApprovedDeviceID string            `json:"approved_device_id,omitempty"`
	ApprovedAt       *time.Time        `json:"approved_at,omitempty"`
}

func (p PendingDevice) Validate() error {
	if err := validIDField("pending id", p.ID); err != nil {
		return err
	}
	if err := validIDField("account id", p.AccountID); err != nil {
		return err
	}
	if !ValidApprovalCode(p.Code) {
		return invalid("invalid approval code %q", p.Code)
	}
	return validName("device name", p.Name)
}

type DeviceApproveRequest struct {
	Versioned
	PendingID string `json:"pending_id,omitempty"`
	Code      string `json:"code,omitempty"`
}

func (r DeviceApproveRequest) Validate() error {
	if r.PendingID == "" && r.Code == "" {
		return invalid("device approval requires pending_id or code")
	}
	if r.PendingID != "" {
		if err := validIDField("pending id", r.PendingID); err != nil {
			return err
		}
	}
	if r.Code != "" && !ValidApprovalCode(r.Code) {
		return invalid("invalid approval code %q", r.Code)
	}
	return nil
}

type ChallengeRequest struct {
	Versioned
	DeviceID string `json:"device_id"`
}

func (r ChallengeRequest) Validate() error { return validIDField("device id", r.DeviceID) }

type Challenge struct {
	Versioned
	Nonce    []byte    `json:"nonce"`
	Host     string    `json:"host"`
	DeviceID string    `json:"device_id"`
	IssuedAt time.Time `json:"issued_at"`
}

func (c Challenge) Validate() error {
	if len(c.Nonce) != ChallengeNonceSize {
		return invalid("challenge nonce has %d bytes", len(c.Nonce))
	}
	if c.Host == "" {
		return invalid("challenge host is empty")
	}
	return validIDField("device id", c.DeviceID)
}

type SignIn struct {
	Versioned
	DeviceID  string `json:"device_id"`
	Nonce     []byte `json:"nonce"`
	Signature []byte `json:"signature"`
}

func (s SignIn) Validate() error {
	if err := validIDField("device id", s.DeviceID); err != nil {
		return err
	}
	if len(s.Nonce) != ChallengeNonceSize {
		return invalid("nonce has %d bytes", len(s.Nonce))
	}
	if len(s.Signature) != ed25519.SignatureSize {
		return invalid("signature has %d bytes", len(s.Signature))
	}
	return nil
}

type Session struct {
	Versioned
	Token     string    `json:"token"`
	DeviceID  string    `json:"device_id"`
	AccountID string    `json:"account_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s Session) Validate() error {
	if strings.TrimSpace(s.Token) == "" {
		return invalid("session token is empty")
	}
	if err := validIDField("device id", s.DeviceID); err != nil {
		return err
	}
	if err := validIDField("account id", s.AccountID); err != nil {
		return err
	}
	if s.ExpiresAt.IsZero() {
		return invalid("session expiry is zero")
	}
	return nil
}

type MeResponse struct {
	Versioned
	Account Account `json:"account"`
	Device  Device  `json:"device"`
}

func (m MeResponse) Validate() error {
	if err := m.Account.Validate(); err != nil {
		return err
	}
	return m.Device.Validate()
}

type DeviceList struct {
	Versioned
	Devices []Device `json:"devices"`
}

func (l DeviceList) Validate() error {
	for _, d := range l.Devices {
		if err := d.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type PendingDeviceList struct {
	Versioned
	Pending []PendingDevice `json:"pending"`
}

func (l PendingDeviceList) Validate() error {
	for _, p := range l.Pending {
		if err := p.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type Contact struct {
	Versioned
	Owner   string    `json:"owner"`
	Peer    string    `json:"peer"`
	AddedAt time.Time `json:"added_at"`
}

func (c Contact) Validate() error {
	if err := validIDField("contact owner", c.Owner); err != nil {
		return err
	}
	return validIDField("contact peer", c.Peer)
}

type ContactRequest struct {
	Versioned
	Peer  string `json:"peer,omitempty"`
	Email string `json:"email,omitempty"`
}

func (r ContactRequest) Validate() error {
	switch {
	case r.Peer != "" && r.Email != "":
		return invalid("contact request names both peer and email")
	case r.Email != "":
		return ValidEmail(r.Email)
	default:
		return validIDField("contact peer", r.Peer)
	}
}

type ContactStatus struct {
	Versioned
	Contact Contact `json:"contact"`
	Paired  bool    `json:"paired"`
	Email   string  `json:"email,omitempty"`
	Name    string  `json:"name,omitempty"`
}

func (c ContactStatus) Validate() error { return c.Contact.Validate() }

type ContactList struct {
	Versioned
	Contacts []ContactStatus `json:"contacts"`
}

func (l ContactList) Validate() error {
	for _, c := range l.Contacts {
		if err := c.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type Postcode struct {
	Versioned
	ID         string    `json:"id"`
	AccountID  string    `json:"account_id"`
	Label      string    `json:"label"`
	Upstream   string    `json:"upstream,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	SharedWith []string  `json:"shared_with,omitempty"`
}

func (p Postcode) Validate() error {
	if err := validPostcodeField("postcode", p.ID); err != nil {
		return err
	}
	if err := validIDField("account id", p.AccountID); err != nil {
		return err
	}
	if err := validName("postcode label", p.Label); err != nil {
		return err
	}
	return validUpstream(p.Upstream)
}

type PostcodeCreateRequest struct {
	Versioned
	Label    string `json:"label"`
	Upstream string `json:"upstream,omitempty"`
}

func (r PostcodeCreateRequest) Validate() error {
	if err := validName("postcode label", r.Label); err != nil {
		return err
	}
	return validUpstream(r.Upstream)
}

type PostcodeLabelRequest struct {
	Versioned
	Label string `json:"label"`
}

func (r PostcodeLabelRequest) Validate() error { return validName("postcode label", r.Label) }

type PostcodeList struct {
	Versioned
	Postcodes []Postcode `json:"postcodes"`
}

func (l PostcodeList) Validate() error {
	for _, p := range l.Postcodes {
		if err := p.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type SharedPostcode struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type SharedPostcodeList struct {
	Versioned
	Owner     string           `json:"owner"`
	Postcodes []SharedPostcode `json:"postcodes"`
}

func (l SharedPostcodeList) Validate() error {
	if err := validIDField("postcode owner", l.Owner); err != nil {
		return err
	}
	for _, p := range l.Postcodes {
		if err := validPostcodeField("postcode", p.ID); err != nil {
			return err
		}
	}
	return nil
}

type MailKind string

const (
	MailLetter   MailKind = "letter"
	MailQuestion MailKind = "question"
	MailReceipt  MailKind = "receipt"
)

type MailHeader struct {
	Versioned
	ID           string    `json:"id"`
	From         string    `json:"from"`
	FromDevice   string    `json:"from_device"`
	To           string    `json:"to"`
	Kind         MailKind  `json:"kind"`
	InReplyTo    string    `json:"in_reply_to,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	PayloadSize  int64     `json:"payload_size"`
	PayloadHash  string    `json:"payload_hash"`
	FromPostcode string    `json:"from_postcode,omitempty"`
	ToPostcode   string    `json:"to_postcode,omitempty"`
	FromGrant    string    `json:"from_grant,omitempty"`
	ToGrant      string    `json:"to_grant,omitempty"`
}

func (m MailHeader) Validate() error {
	for _, f := range []struct{ name, v string }{
		{"mail id", m.ID}, {"sender", m.From}, {"sending device", m.FromDevice}, {"recipient", m.To},
	} {
		if err := validIDField(f.name, f.v); err != nil {
			return err
		}
	}
	switch m.Kind {
	case MailLetter, MailQuestion, MailReceipt:
	default:
		return invalid("unknown mail kind %q", m.Kind)
	}
	if m.InReplyTo != "" {
		if err := validIDField("in_reply_to", m.InReplyTo); err != nil {
			return err
		}
	}
	if m.PayloadSize < 0 || m.PayloadSize > MaxMailSize {
		return invalid("payload size %d out of range", m.PayloadSize)
	}
	if !ValidHash(m.PayloadHash) {
		return invalid("invalid payload hash")
	}
	if (m.FromPostcode == "") == (m.FromGrant == "") {
		return invalid("mail must set exactly one of from_postcode or from_grant")
	}
	if (m.ToPostcode == "") == (m.ToGrant == "") {
		return invalid("mail must set exactly one of to_postcode or to_grant")
	}
	if m.FromPostcode != "" {
		if err := validPostcodeField("from_postcode", m.FromPostcode); err != nil {
			return err
		}
	}
	if m.ToPostcode != "" {
		if err := validPostcodeField("to_postcode", m.ToPostcode); err != nil {
			return err
		}
	}
	if m.FromGrant != "" {
		if err := validIDField("from_grant", m.FromGrant); err != nil {
			return err
		}
	}
	if m.ToGrant != "" {
		if err := validIDField("to_grant", m.ToGrant); err != nil {
			return err
		}
	}
	return nil
}

type ReceiptKind string

const (
	ReceiptDelivered ReceiptKind = "delivered"
	ReceiptMarked    ReceiptKind = "marked"
	ReceiptRead      ReceiptKind = "read"
)

type Receipt struct {
	Versioned
	MailID string      `json:"mail_id"`
	Kind   ReceiptKind `json:"kind"`
	Parts  []string    `json:"parts,omitempty"`
	At     time.Time   `json:"at"`
}

func (r Receipt) Validate() error {
	if err := validIDField("receipt mail id", r.MailID); err != nil {
		return err
	}
	switch r.Kind {
	case ReceiptDelivered, ReceiptRead:
		if len(r.Parts) > 0 {
			return invalid("%s receipt must not carry parts", r.Kind)
		}
		return nil
	case ReceiptMarked:
		if len(r.Parts) == 0 || len(r.Parts) > MaxLetterParts {
			return invalid("marked receipt has %d parts", len(r.Parts))
		}
		return nil
	default:
		return invalid("unknown receipt kind %q", r.Kind)
	}
}

type ReaderQuestion struct {
	Versioned
	GrantID    string    `json:"grant_id"`
	GrantLabel string    `json:"grant_label"`
	Question   string    `json:"question"`
	Context    string    `json:"context,omitempty"`
	AskedAt    time.Time `json:"asked_at"`
}

func (q ReaderQuestion) Validate() error {
	if err := validIDField("grant id", q.GrantID); err != nil {
		return err
	}
	if err := validName("grant label", q.GrantLabel); err != nil {
		return err
	}
	if strings.TrimSpace(q.Question) == "" || len(q.Question) > MaxReaderReplySize {
		return invalid("question size out of range")
	}
	return nil
}

type MailboxFrameType string

const (
	FrameMail    MailboxFrameType = "mail"
	FrameAck     MailboxFrameType = "ack"
	FrameRead    MailboxFrameType = "read"
	FrameError   MailboxFrameType = "error"
	FrameServe   MailboxFrameType = "serve"
	FrameServing MailboxFrameType = "serving"
)

type MailboxFrame struct {
	Versioned
	Type      MailboxFrameType `json:"type"`
	Mail      *MailHeader      `json:"mail,omitempty"`
	MailID    string           `json:"mail_id,omitempty"`
	Error     string           `json:"error,omitempty"`
	Postcodes []string         `json:"postcodes,omitempty"`
}

func (f MailboxFrame) Validate() error {
	switch f.Type {
	case FrameMail:
		if f.Mail == nil {
			return invalid("mail frame missing header")
		}
		return f.Mail.Validate()
	case FrameAck, FrameRead:
		return validIDField("mail id", f.MailID)
	case FrameError:
		if f.Error == "" {
			return invalid("error frame missing message")
		}
		return nil
	case FrameServe, FrameServing:
		for _, p := range f.Postcodes {
			if err := validPostcodeField("served postcode", p); err != nil {
				return err
			}
		}
		return nil
	default:
		return invalid("unknown mailbox frame type %q", f.Type)
	}
}

type Grant struct {
	Versioned
	ID        string     `json:"id"`
	AccountID string     `json:"account_id"`
	Label     string     `json:"label"`
	TokenHash string     `json:"token_hash"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"revoked_at,omitempty"`
}

func (g Grant) Validate() error {
	if err := validIDField("grant id", g.ID); err != nil {
		return err
	}
	if err := validIDField("account id", g.AccountID); err != nil {
		return err
	}
	if err := validName("grant label", g.Label); err != nil {
		return err
	}
	if !ValidHash(g.TokenHash) {
		return invalid("invalid grant token hash")
	}
	return nil
}

type GrantCreateRequest struct {
	Versioned
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (r GrantCreateRequest) Validate() error {
	if err := validName("grant label", r.Label); err != nil {
		return err
	}
	if r.ExpiresAt.IsZero() {
		return invalid("grant expiry is zero")
	}
	return nil
}

type GrantRotateRequest struct {
	Versioned
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
}

func (r GrantRotateRequest) Validate() error {
	if r.ExpiresAt != nil && r.ExpiresAt.IsZero() {
		return invalid("grant expiry is zero")
	}
	return nil
}

type GrantCreateResponse struct {
	Versioned
	Grant Grant  `json:"grant"`
	Token string `json:"token"`
}

func (r GrantCreateResponse) Validate() error {
	if err := r.Grant.Validate(); err != nil {
		return err
	}
	if strings.TrimSpace(r.Token) == "" {
		return invalid("grant token is empty")
	}
	return nil
}

type GrantList struct {
	Versioned
	Grants []Grant `json:"grants"`
}

func (l GrantList) Validate() error {
	for _, g := range l.Grants {
		if err := g.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type Object struct {
	Versioned
	ID        string    `json:"id"`
	AccountID string    `json:"account_id"`
	Name      string    `json:"name"`
	Origin    string    `json:"origin,omitempty"`
	CreatedAt time.Time `json:"created_at"`
	Latest    int       `json:"latest"`
}

func (o Object) Validate() error {
	if err := validIDField("object id", o.ID); err != nil {
		return err
	}
	if err := validIDField("account id", o.AccountID); err != nil {
		return err
	}
	if err := validName("object name", o.Name); err != nil {
		return err
	}
	if o.Latest < 0 {
		return invalid("object latest version %d is negative", o.Latest)
	}
	return nil
}

type FileEntry struct {
	Path string `json:"path"`
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

type ObjectVersion struct {
	Versioned
	ObjectID  string      `json:"object_id"`
	Number    int         `json:"number"`
	Base      int         `json:"base"`
	Device    string      `json:"device"`
	CreatedAt time.Time   `json:"created_at"`
	Files     []FileEntry `json:"files"`
}

func (v ObjectVersion) Validate() error {
	if err := validIDField("object id", v.ObjectID); err != nil {
		return err
	}
	if err := validIDField("pushing device", v.Device); err != nil {
		return err
	}
	if v.Number < 1 || v.Base < 0 || v.Base >= v.Number {
		return invalid("object version %d on base %d", v.Number, v.Base)
	}
	if !slices.IsSortedFunc(v.Files, func(a, b FileEntry) int { return strings.Compare(a.Path, b.Path) }) {
		return invalid("object version files are not sorted")
	}
	for i, f := range v.Files {
		if i > 0 && v.Files[i-1].Path == f.Path {
			return invalid("duplicate path %q", f.Path)
		}
		if err := ValidPath(f.Path); err != nil {
			return err
		}
		if !ValidHash(f.Hash) {
			return invalid("invalid hash for %q", f.Path)
		}
		if f.Size < 0 || f.Size > MaxObjectFileSize {
			return invalid("file %q size %d out of range", f.Path, f.Size)
		}
	}
	return nil
}

type ObjectCreateRequest struct {
	Versioned
	Name   string `json:"name"`
	Origin string `json:"origin,omitempty"`
}

func (r ObjectCreateRequest) Validate() error { return validName("object name", r.Name) }

type ObjectList struct {
	Versioned
	Objects []Object `json:"objects"`
}

func (l ObjectList) Validate() error {
	for _, o := range l.Objects {
		if err := o.Validate(); err != nil {
			return err
		}
	}
	return nil
}

type MissingFilesRequest struct {
	Versioned
	Files []FileEntry `json:"files"`
}

func (r MissingFilesRequest) Validate() error {
	for _, f := range r.Files {
		if err := ValidPath(f.Path); err != nil {
			return err
		}
		if !ValidHash(f.Hash) {
			return invalid("invalid hash for %q", f.Path)
		}
		if f.Size < 0 {
			return invalid("negative size for %q", f.Path)
		}
	}
	return nil
}

type MissingFilesResponse struct {
	Versioned
	Missing []string `json:"missing"`
}

func (r MissingFilesResponse) Validate() error {
	for _, h := range r.Missing {
		if !ValidHash(h) {
			return invalid("invalid missing hash %q", h)
		}
	}
	return nil
}

type ObjectPushConflict struct {
	Versioned
	Latest int `json:"latest"`
}

func (c ObjectPushConflict) Validate() error {
	if c.Latest < 0 {
		return invalid("negative latest version")
	}
	return nil
}
