// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package mailbox implements the lemongrass Mailbox post office, letter packing/unpacking,
// and local state stored under ~/.lemongrass.
package mailbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/config"
	"github.com/faizalv/lemongrass/internal/privfs"
)

// Config mirrors ui/src/main/mailbox.ts's shape in ~/.lemongrass/mailbox.json.
type Config struct {
	Projects []ProjectAlias `json:"projects"`
	Grants   []Grant        `json:"grants"`
	Tunnel   Tunnel         `json:"tunnel"`
}

// ProjectAlias names a registered project on the local post office, with an optional postcode.
type ProjectAlias struct {
	Alias     string `json:"alias"`
	ProjectID string `json:"projectId"`
	Postcode  string `json:"postcode,omitempty"`
}

// Grant is one external reader's access on the local post office, identified only by token hash.
type Grant struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	ExpiresAt time.Time `json:"expiresAt"`
	Revoked   bool      `json:"revoked"`
	CreatedAt time.Time `json:"createdAt"`
	TokenHash string    `json:"tokenHash"`
}

// Tunnel is on while Until is in the future.
type Tunnel struct {
	Provider  string    `json:"provider"`
	Authtoken string    `json:"authtoken,omitempty"`
	Domain    string    `json:"domain,omitempty"`
	LocalPort int       `json:"localPort,omitempty"`
	Until     time.Time `json:"until"`
}

func ConfigPath() string {
	return filepath.Join(config.Dir(), "mailbox.json")
}

func StatePath() string {
	return filepath.Join(config.Dir(), "mailbox-state.json")
}

func BlobsDir() string {
	return filepath.Join(config.Dir(), "mailbox-blobs")
}

// MigrateNodeConfig performs a one-time idempotent migration from node.json to mailbox.json
// inside dir. When mailbox.json already exists or node.json is absent, it does nothing.
// Tokens, projects, and tunnel settings are preserved; legacy grant shares are dropped.
func MigrateNodeConfig(dir string) (bool, error) {
	dst := filepath.Join(dir, "mailbox.json")
	if _, err := os.Stat(dst); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, fmt.Errorf("mailbox: checking %s: %w", dst, err)
	}
	src := filepath.Join(dir, "node.json")
	raw, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("mailbox: reading %s: %w", src, err)
	}
	// Unmarshal into Config, which omits the legacy Grant.Shares field.
	var cfg Config
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return false, fmt.Errorf("mailbox: parsing %s: %w", src, err)
	}
	if cfg.Projects == nil {
		cfg.Projects = []ProjectAlias{}
	}
	if cfg.Grants == nil {
		cfg.Grants = []Grant{}
	}
	if err := privfs.MkdirAll(dir); err != nil {
		return false, fmt.Errorf("mailbox: creating %s: %w", dir, err)
	}
	out, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return false, fmt.Errorf("mailbox: marshaling migrated config: %w", err)
	}
	// Re-check immediately before write so a concurrent migrator is never clobbered.
	if _, err := os.Stat(dst); err == nil {
		return false, nil
	}
	if err := atomicfile.Write(dst, out, 0o600); err != nil {
		return false, fmt.Errorf("mailbox: writing %s: %w", dst, err)
	}
	return true, nil
}

// LoadConfig reads mailbox.json, returning an empty config when the file does not exist.
func LoadConfig(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("mailbox: reading %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("mailbox: parsing %s: %w", path, err)
	}
	return cfg, nil
}

// Store rereads mailbox.json whenever its mtime or size changes, so a revoke or rotation
// lands even when a reload hint is lost.
type Store struct {
	path string

	mu      sync.Mutex
	cfg     Config
	modTime time.Time
	size    int64
	loaded  bool
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) Path() string {
	return s.path
}

// Config returns the current config, reloading it first when the file changed.
func (s *Store) Config() (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var modTime time.Time
	var size int64
	info, err := os.Stat(s.path)
	switch {
	case err == nil:
		modTime, size = info.ModTime(), info.Size()
	case !os.IsNotExist(err):
		return Config{}, fmt.Errorf("mailbox: reading %s: %w", s.path, err)
	}
	if s.loaded && modTime.Equal(s.modTime) && size == s.size {
		return s.cfg, nil
	}
	cfg, err := LoadConfig(s.path)
	if err != nil {
		return Config{}, err
	}
	s.cfg, s.modTime, s.size, s.loaded = cfg, modTime, size, true
	return cfg, nil
}

// Reload forces the next Config call to read the file again.
func (s *Store) Reload() {
	s.mu.Lock()
	s.loaded = false
	s.mu.Unlock()
}
