// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMigrateNodeConfigKeepsTokensDropsSharesAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	token, hash, err := MintToken()
	if err != nil {
		t.Fatal(err)
	}
	legacy := `{
  "projects": [{"alias": "demo-app", "projectId": "proj-1"}],
  "grants": [{
    "id": "g1",
    "label": "Alice",
    "shares": [{"alias": "demo-app", "books": ["guide"], "tasks": ["t1"]}],
    "expiresAt": "2027-01-01T00:00:00Z",
    "revoked": false,
    "createdAt": "2026-12-01T00:00:00Z",
    "tokenHash": "` + hash + `"
  }],
  "tunnel": {"provider": "ngrok", "domain": "demo.ngrok.app", "until": "2026-12-10T10:00:00Z"}
}`
	if err := os.WriteFile(filepath.Join(dir, "node.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	migrated, err := MigrateNodeConfig(dir)
	if err != nil {
		t.Fatalf("MigrateNodeConfig: %v", err)
	}
	if !migrated {
		t.Fatal("expected first migration to return true")
	}

	raw, err := os.ReadFile(filepath.Join(dir, "mailbox.json"))
	if err != nil {
		t.Fatalf("reading mailbox.json: %v", err)
	}
	if strings.Contains(string(raw), `"shares"`) {
		t.Fatalf("migrated mailbox.json still contains shares:\n%s", string(raw))
	}

	cfg, err := LoadConfig(filepath.Join(dir, "mailbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Grants) != 1 || cfg.Grants[0].TokenHash != hash || cfg.Grants[0].Label != "Alice" {
		t.Fatalf("unexpected migrated grants: %+v", cfg.Grants)
	}
	if len(cfg.Projects) != 1 || cfg.Projects[0].Alias != "demo-app" {
		t.Fatalf("unexpected migrated projects: %+v", cfg.Projects)
	}
	if cfg.Tunnel.Domain != "demo.ngrok.app" {
		t.Fatalf("unexpected migrated tunnel: %+v", cfg.Tunnel)
	}

	// Token still authenticates after migration.
	if g, ok := Authenticate(cfg, token, time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)); !ok || g.ID != "g1" {
		t.Fatalf("Authenticate failed after migration: ok=%v g=%+v", ok, g)
	}

	// Second call must be a no-op and never overwrite mailbox.json.
	edited := cfg
	edited.Grants[0].Label = "Alice Updated"
	editedBytes, _ := json.Marshal(edited)
	if err := os.WriteFile(filepath.Join(dir, "mailbox.json"), editedBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	migrated2, err := MigrateNodeConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	if migrated2 {
		t.Fatal("expected second migration to be a no-op")
	}
	cfg2, err := LoadConfig(filepath.Join(dir, "mailbox.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg2.Grants[0].Label != "Alice Updated" {
		t.Fatalf("second migration clobbered mailbox.json: %+v", cfg2.Grants)
	}
}

func TestTokenAuthRejectsExpiredRevokedAndBadPrefix(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	tok1, hash1, _ := MintToken()
	tok2, hash2, _ := MintToken()
	tok3, hash3, _ := MintToken()
	cfg := Config{
		Grants: []Grant{
			{ID: "live", TokenHash: hash1, ExpiresAt: now.Add(time.Hour)},
			{ID: "revoked", TokenHash: hash2, ExpiresAt: now.Add(time.Hour), Revoked: true},
			{ID: "expired", TokenHash: hash3, ExpiresAt: now.Add(-time.Minute)},
		},
	}
	if g, ok := Authenticate(cfg, tok1, now); !ok || g.ID != "live" {
		t.Fatalf("live token failed: ok=%v g=%+v", ok, g)
	}
	if _, ok := Authenticate(cfg, tok2, now); ok {
		t.Fatal("revoked token accepted")
	}
	if _, ok := Authenticate(cfg, tok3, now); ok {
		t.Fatal("expired token accepted")
	}
	if _, ok := Authenticate(cfg, "slk_wrong", now); ok {
		t.Fatal("wrong prefix accepted")
	}
}
