// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package link

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/config"
	"github.com/faizalv/lemongrass/internal/privfs"
)

const DefaultServerURL = "https://link.sankasten.com"

// PendingEnrollment holds an in-progress device addition request waiting for approval.
type PendingEnrollment struct {
	ID         string    `json:"id"`
	AccountID  string    `json:"account_id"`
	Code       string    `json:"code"`
	DeviceName string    `json:"device_name"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// DeviceConfig is persisted at mode 0600 in ~/.lemongrass/link.json.
// PrivateKey and SessionToken must never be sent over IPC or exposed to the renderer.
type DeviceConfig struct {
	V                int                `json:"v"`
	ServerURL        string             `json:"server_url"`
	AccountID        string             `json:"account_id,omitempty"`
	AccountName      string             `json:"account_name,omitempty"`
	DeviceID         string             `json:"device_id,omitempty"`
	DeviceName       string             `json:"device_name,omitempty"`
	PrivateKey       ed25519.PrivateKey `json:"private_key,omitempty"`
	SessionToken     string             `json:"session_token,omitempty"`
	SessionExpiresAt time.Time          `json:"session_expires_at,omitzero"`
	Pending          *PendingEnrollment `json:"pending,omitempty"`
}

func ConfigPath() string {
	return filepath.Join(config.Dir(), "link.json")
}

func StatePath() string {
	return filepath.Join(config.Dir(), "link-state.json")
}

func GenerateKeyPair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("link: generating ed25519 key: %w", err)
	}
	return pub, priv, nil
}

// ChallengeMessage builds the exact canonical bytes signed for POST /v1/auth/signin.
func ChallengeMessage(ch Challenge) []byte {
	return []byte(strings.Join([]string{
		"sankasten-link sign-in v1",
		ch.Host,
		ch.DeviceID,
		hex.EncodeToString(ch.Nonce),
		ch.IssuedAt.UTC().Format(time.RFC3339Nano),
	}, "\n"))
}

// SignChallenge signs a sign-in challenge with the device's Ed25519 private key.
func SignChallenge(priv ed25519.PrivateKey, ch Challenge) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("link: invalid ed25519 private key")
	}
	return ed25519.Sign(priv, ChallengeMessage(ch)), nil
}

// ReaderURL returns the account's MCP reader gateway URL.
func ReaderURL(serverURL, accountID string) string {
	if accountID == "" {
		return ""
	}
	base := strings.TrimRight(serverURL, "/")
	if base == "" {
		base = DefaultServerURL
	}
	return base + "/" + accountID + "/mcp"
}

func LoadDeviceConfig(path string) (DeviceConfig, bool, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return DeviceConfig{V: FormatVersion, ServerURL: DefaultServerURL}, false, nil
	}
	if err != nil {
		return DeviceConfig{}, false, fmt.Errorf("link: reading %s: %w", path, err)
	}
	var cfg DeviceConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return DeviceConfig{}, false, fmt.Errorf("link: parsing %s: %w", path, err)
	}
	if cfg.ServerURL == "" {
		cfg.ServerURL = DefaultServerURL
	}
	return cfg, true, nil
}

func SaveDeviceConfig(path string, cfg DeviceConfig) error {
	if err := privfs.MkdirAll(filepath.Dir(path)); err != nil {
		return fmt.Errorf("link: creating config dir: %w", err)
	}
	cfg.V = FormatVersion
	if cfg.ServerURL == "" {
		cfg.ServerURL = DefaultServerURL
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("link: marshaling device config: %w", err)
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return fmt.Errorf("link: writing %s: %w", path, err)
	}
	return nil
}

func (c DeviceConfig) Configured() bool {
	return c.AccountID != "" && c.DeviceID != "" && len(c.PrivateKey) == ed25519.PrivateKeySize
}
