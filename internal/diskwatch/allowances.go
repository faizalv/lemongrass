// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package diskwatch

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/faizalv/lemongrass/internal/config"
	"github.com/faizalv/lemongrass/internal/privfs"
)

// AllowancesPath is where active agent tab disk allowances are persisted across daemon restarts.
func AllowancesPath() string {
	return filepath.Join(config.Dir(), "disk-allowances.json")
}

// LoadAllowances configures persistence at path and restores any non-expired agent allowances.
func (w *Watch) LoadAllowances(path string, now time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.allowancesPath = path
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("diskwatch: read allowances: %w", err)
	}
	var saved map[string]int64
	if err := json.Unmarshal(data, &saved); err != nil {
		return fmt.Errorf("diskwatch: parse allowances: %w", err)
	}
	for id, ms := range saved {
		until := time.UnixMilli(ms)
		if id == "" || !until.After(now) {
			continue
		}
		g := group{kind: KindAgent, id: id}
		a := w.accounts[g]
		if a == nil {
			a = &account{}
			w.accounts[g] = a
		}
		if until.After(a.allowedUntil) {
			a.allowedUntil = until
		}
	}
	return nil
}

func (w *Watch) activeAllowancesLocked(now time.Time) map[string]int64 {
	active := make(map[string]int64)
	for g, a := range w.accounts {
		if g.kind == KindAgent && a.allowedUntil.After(now) {
			active[g.id] = a.allowedUntil.UnixMilli()
		}
	}
	return active
}

func (w *Watch) writeAllowances(path string, active map[string]int64) {
	if path == "" {
		return
	}
	if err := privfs.MkdirAll(filepath.Dir(path)); err != nil {
		if w.Logf != nil {
			w.Logf("diskwatch: create allowances dir: %v", err)
		}
		return
	}
	data, err := json.Marshal(active)
	if err != nil {
		if w.Logf != nil {
			w.Logf("diskwatch: marshal allowances: %v", err)
		}
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		if w.Logf != nil {
			w.Logf("diskwatch: write allowances: %v", err)
		}
		return
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		if w.Logf != nil {
			w.Logf("diskwatch: replace allowances: %v", err)
		}
	}
}
