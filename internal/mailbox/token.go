// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package mailbox

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"time"
)

const tokenPrefix = "lgn_"

// Lowercase unpadded base32 matches the reader mail standard and Link id alphabet.
var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

const (
	idBytes       = 10 // 80 random bits -> 16 chars
	postcodeBytes = 5  // 40 random bits -> 8 chars
)

// MintToken returns a new local reader token and the hash mailbox.json stores for it.
func MintToken() (token, hash string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", err
	}
	token = tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)
	return token, HashToken(token), nil
}

// HashToken is the hex SHA-256 of the whole token, prefix included.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Authenticate returns the live grant a token belongs to, failing alike for unknown, expired and revoked tokens.
func Authenticate(cfg Config, token string, now time.Time) (Grant, bool) {
	if !strings.HasPrefix(token, tokenPrefix) {
		return Grant{}, false
	}
	hash := []byte(HashToken(token))
	var found Grant
	ok := false
	for _, g := range cfg.Grants {
		if subtle.ConstantTimeCompare(hash, []byte(g.TokenHash)) == 1 {
			found, ok = g, true
		}
	}
	if !ok || found.Revoked || !now.Before(found.ExpiresAt) {
		return Grant{}, false
	}
	return found, true
}

// NewMailID returns a random 16-character lowercase base32 mail id.
func NewMailID() string {
	b := make([]byte, idBytes)
	if _, err := rand.Read(b); err != nil {
		panic("mailbox: no randomness: " + err.Error())
	}
	return idEncoding.EncodeToString(b)
}

// ValidMailID reports whether s is a valid 16-character lowercase base32 mail id.
func ValidMailID(s string) bool {
	if len(s) != idEncoding.EncodedLen(idBytes) {
		return false
	}
	b, err := idEncoding.DecodeString(s)
	return err == nil && len(b) == idBytes
}

// NewPostcode returns a random 8-character lowercase base32 postcode.
func NewPostcode() string {
	b := make([]byte, postcodeBytes)
	if _, err := rand.Read(b); err != nil {
		panic("mailbox: no randomness: " + err.Error())
	}
	return idEncoding.EncodeToString(b)
}

// ValidPostcode reports whether s is a valid 8-character lowercase base32 postcode.
func ValidPostcode(s string) bool {
	if len(s) != idEncoding.EncodedLen(postcodeBytes) {
		return false
	}
	b, err := idEncoding.DecodeString(s)
	return err == nil && len(b) == postcodeBytes
}
