// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package restergate

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/vault"
)

// mixedServer logs alice in for a bearer token and answers /api/whoami with whoever the
// Authorization header names: alice by her token, ops by basic auth while open is set, else 401.
func mixedServer(t *testing.T, open *atomic.Bool, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"access_token": "alice-tok"})
	})
	mux.HandleFunc("/api/whoami", func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("Authorization") == "Bearer alice-tok" {
			w.Write([]byte("alice"))
			return
		}
		if u, p, ok := r.BasicAuth(); ok && u == "ops" && p == "pw" && open.Load() {
			w.Write([]byte("ops"))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func putMixedRester(t *testing.T, baseURL string) *testSvc {
	t.Helper()
	svc := newTestService(t)
	if err := svc.SetPassphrase("root-secret"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	api := vault.ResterAPI{
		LoginEndpoint:   "/login",
		TokenPath:       "access_token",
		FixedTTLSeconds: 3600,
		TokenPlacement:  vault.TokenPlacement{Kind: vault.PlacementHeader, Name: "Authorization", Prefix: "Bearer "},
	}
	r := vault.NewAPIRester(baseURL, api, []vault.ResterUser{
		{Name: "alice", Fields: map[string]string{"u": "alice"}},
		{Name: "ops", Fields: map[string]string{"username": "ops", "password": "pw"}, BasicAuth: true},
	})
	if err := svc.PutRester("root-secret", "test-rester", r); err != nil {
		t.Fatalf("PutRester: %v", err)
	}
	return svc
}

func TestBasicAuthUserBesideALoginUserOnAChannel(t *testing.T) {
	var open atomic.Bool
	var hits atomic.Int32
	open.Store(true)
	svc := putMixedRester(t, mixedServer(t, &open, &hits).URL)
	c, err := svc.CreateHTTPChannel("root-secret", "test-channel", "test-rester", vault.DefaultEnvironment, vault.TypeAPI, vault.HTTPScope{Methods: []string{"GET"}}, nil, time.Hour)
	if err != nil {
		t.Fatalf("CreateHTTPChannel: %v", err)
	}

	for _, user := range []string{"alice", "ops"} {
		result, err := svc.RequestHTTP(c.ID, user, "GET", "/api/whoami", nil, "", nil)
		if err != nil || result.Status != 200 || result.Body != user {
			t.Fatalf("RequestHTTP as %s = %v status %d body %q, want 200 %q", user, err, result.Status, result.Body, user)
		}
	}

	open.Store(false)
	hits.Store(0)
	result, err := svc.RequestHTTP(c.ID, "ops", "GET", "/api/whoami", nil, "", nil)
	if err != nil {
		t.Fatalf("RequestHTTP as ops after a success = %v, want the 401 back as a result, not a stale-token error", err)
	}
	if result.Status != http.StatusUnauthorized || hits.Load() != 1 {
		t.Errorf("status %d after %d requests, want 401 after 1 (no retry)", result.Status, hits.Load())
	}

	_, err = svc.RequestHTTP(c.ID, "ops", "GET", "/api/whoami", nil, "", []vault.Header{{Name: "Authorization", Value: "Basic eDp5"}})
	if err == nil || !strings.Contains(err.Error(), `the vault adds the "Authorization" header itself`) {
		t.Errorf("a call's own Authorization as ops = %v, want it refused", err)
	}
}

func TestBasicAuthUserOnAHumanCall(t *testing.T) {
	var open atomic.Bool
	var hits atomic.Int32
	open.Store(true)
	svc := putMixedRester(t, mixedServer(t, &open, &hits).URL)

	for _, user := range []string{"ops", "alice"} {
		result, err := svc.HumanRequest("root-secret", humanCall(user, "GET", "/api/whoami"))
		if err != nil || result.Status != 200 || result.Body != user {
			t.Fatalf("HumanRequest as %s = %v status %d body %q, want 200 %q", user, err, result.Status, result.Body, user)
		}
	}
}

func TestBasicAuthUserHasNoLoginToTest(t *testing.T) {
	svc := newTestService(t)
	user := vault.ResterUser{Name: "ops", Fields: map[string]string{"username": "ops"}, BasicAuth: true}
	err := svc.TestResterLogin(vault.ResterAPI{LoginEndpoint: "/login"}, vault.Environment{Name: "default", BaseURL: "http://127.0.0.1:1"}, user)
	if err == nil || !strings.Contains(err.Error(), "no login call to test") {
		t.Errorf("TestResterLogin for a basic auth user = %v, want a plain refusal", err)
	}
}
