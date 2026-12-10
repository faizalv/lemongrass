// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package linksvc runs the dedicated lgrassd link daemon: persistent mailbox WebSocket,
// project biblio/ object sync, contacts, postcodes, Link reader grants, and Link mail.
package linksvc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/faizalv/lemongrass/internal/atomicfile"
	"github.com/faizalv/lemongrass/internal/linksync"
	"github.com/faizalv/lemongrass/internal/privfs"
)

// RejectionNotice records an incoming Link letter whose hash matched but payload failed format validation.
type RejectionNotice struct {
	MailID    string    `json:"mailId"`
	ProjectID string    `json:"projectId"`
	From      string    `json:"from"`
	Reason    string    `json:"reason"`
	At        time.Time `json:"at"`
}

// deviceState is persisted at mode 0600 in ~/.lemongrass/link-state.json outside every project's biblio/.
type deviceState struct {
	V                int                                   `json:"v"`
	Sync             map[string]*linksync.ProjectSyncState `json:"sync"`
	ProjectPostcodes map[string]string                     `json:"project_postcodes"`
	Unread           map[string][]string                   `json:"unread"`
	ReadReceiptSent  map[string]bool                       `json:"read_receipt_sent"`
	Notices          []RejectionNotice                     `json:"notices"`
}

func emptyDeviceState() deviceState {
	return deviceState{
		V:                1,
		Sync:             map[string]*linksync.ProjectSyncState{},
		ProjectPostcodes: map[string]string{},
		Unread:           map[string][]string{},
		ReadReceiptSent:  map[string]bool{},
		Notices:          []RejectionNotice{},
	}
}

func loadDeviceState(path string) (deviceState, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return emptyDeviceState(), nil
	}
	if err != nil {
		return deviceState{}, fmt.Errorf("linksvc: reading %s: %w", path, err)
	}
	st := emptyDeviceState()
	if err := json.Unmarshal(raw, &st); err != nil {
		return deviceState{}, fmt.Errorf("linksvc: parsing %s: %w", path, err)
	}
	if st.Sync == nil {
		st.Sync = map[string]*linksync.ProjectSyncState{}
	}
	if st.ProjectPostcodes == nil {
		st.ProjectPostcodes = map[string]string{}
	}
	if st.Unread == nil {
		st.Unread = map[string][]string{}
	}
	if st.ReadReceiptSent == nil {
		st.ReadReceiptSent = map[string]bool{}
	}
	if st.Notices == nil {
		st.Notices = []RejectionNotice{}
	}
	return st, nil
}

func saveDeviceState(path string, st deviceState) error {
	if err := privfs.MkdirAll(filepath.Dir(path)); err != nil {
		return fmt.Errorf("linksvc: creating state dir: %w", err)
	}
	st.V = 1
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("linksvc: marshaling state: %w", err)
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return fmt.Errorf("linksvc: writing %s: %w", path, err)
	}
	return nil
}

func addUnique(list []string, val string) ([]string, bool) {
	if slices.Contains(list, val) {
		return list, false
	}
	return append(list, val), true
}

func removeVal(list []string, val string) ([]string, bool) {
	out := make([]string, 0, len(list))
	removed := false
	for _, s := range list {
		if s == val {
			removed = true
			continue
		}
		out = append(out, s)
	}
	return out, removed
}
