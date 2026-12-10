// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package linksync implements git origin normalization, biblio/ scanning with hash cache,
// Myers line diff and three-way merge, and object sync against Sankasten Link.
package linksync

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// NormalizeOrigin normalizes a git remote URL for cross-device object and postcode matching:
// strips scheme, userinfo, and trailing .git, converts SCP syntax to slash form, and lowercases the host.
func NormalizeOrigin(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// Strip known URI schemes.
	for _, scheme := range []string{"https://", "http://", "ssh://", "git://", "git+https://", "git+ssh://"} {
		if len(s) >= len(scheme) && strings.EqualFold(s[:len(scheme)], scheme) {
			s = s[len(scheme):]
			break
		}
	}
	// Strip userinfo (e.g. git@ or token@) before the first slash.
	if slash := strings.IndexByte(s, '/'); slash >= 0 {
		if at := strings.LastIndexByte(s[:slash], '@'); at >= 0 {
			s = s[at+1:]
		}
	} else if at := strings.LastIndexByte(s, '@'); at >= 0 {
		s = s[at+1:]
	}
	// Convert SCP-style host:org/repo (only when there is a colon before any slash and the
	// part after the colon is not a numeric port followed by slash).
	if colon := strings.IndexByte(s, ':'); colon > 0 {
		slash := strings.IndexByte(s, '/')
		if slash < 0 || colon < slash {
			after := s[colon+1:]
			port := after
			if nextSlash := strings.IndexByte(after, '/'); nextSlash >= 0 {
				port = after[:nextSlash]
			}
			if !isAllDigits(port) {
				s = s[:colon] + "/" + strings.TrimPrefix(after, "/")
			}
		}
	}
	// Lowercase host component.
	if slash := strings.IndexByte(s, '/'); slash >= 0 {
		s = strings.ToLower(s[:slash]) + s[slash:]
	} else {
		s = strings.ToLower(s)
	}
	s = strings.TrimRight(s, "/")
	if len(s) >= 4 && strings.EqualFold(s[len(s)-4:], ".git") {
		s = s[:len(s)-4]
	}
	s = strings.TrimRight(s, "/")
	return s
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// GitOrigin reads and normalizes the `origin` remote URL of projectDir, returning "" if none.
func GitOrigin(projectDir string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "-C", projectDir, "remote", "get-url", "origin")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return NormalizeOrigin(string(out))
}
