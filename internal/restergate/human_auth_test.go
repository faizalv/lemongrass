// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package restergate

import (
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/faizalv/lemongrass/internal/vault"
)

func putAuthRester(t *testing.T, srv *httptest.Server, placement vault.TokenPlacement, headers []vault.Header) *testSvc {
	t.Helper()
	svc := newTestService(t)
	if err := svc.SetPassphrase("root-secret"); err != nil {
		t.Fatalf("SetPassphrase: %v", err)
	}
	domain := newEditableDomain(srv.URL, []vault.ResterUser{
		{Name: "alice", Fields: map[string]string{"u": "alice"}},
		{Name: "ops", Fields: map[string]string{"username": "ops", "password": "pw"}, BasicAuth: true},
	})
	domain.TokenPlacement = placement
	domain.Headers = headers
	if err := svc.PutRester("root-secret", "test-rester", domain.Rester()); err != nil {
		t.Fatalf("PutRester: %v", err)
	}
	return svc
}

func authFor(user string, noUser bool) HumanAuthRequest {
	return HumanAuthRequest{Rester: "test-rester", Environment: vault.DefaultEnvironment, User: user, NoUser: noUser}
}

func TestHumanAuthPlacements(t *testing.T) {
	app := vault.Header{Name: "X-App", Value: "lemon"}
	cases := []struct {
		name      string
		placement vault.TokenPlacement
		headers   []vault.Header
		user      string
		want      HumanAuth
	}{
		{"header", vault.TokenPlacement{Kind: vault.PlacementHeader, Name: "Authorization", Prefix: "Bearer "}, []vault.Header{app}, "alice",
			HumanAuth{Headers: []vault.Header{app, {Name: "Authorization", Value: "Bearer tok1"}}}},
		{"cookie", vault.TokenPlacement{Kind: vault.PlacementCookie, Name: "sid"}, []vault.Header{app}, "alice",
			HumanAuth{Headers: []vault.Header{app, {Name: "Cookie", Value: "sid=tok1"}}}},
		{"cookie joining the rester's", vault.TokenPlacement{Kind: vault.PlacementCookie, Name: "sid"}, []vault.Header{{Name: "Cookie", Value: "lang=en"}}, "alice",
			HumanAuth{Headers: []vault.Header{{Name: "Cookie", Value: "lang=en; sid=tok1"}}}},
		{"query", vault.TokenPlacement{Kind: vault.PlacementQuery, Name: "access_token"}, nil, "alice",
			HumanAuth{Headers: []vault.Header{}, Query: []vault.Header{{Name: "access_token", Value: "tok1"}}}},
		{"basic auth user", vault.TokenPlacement{Kind: vault.PlacementQuery, Name: "access_token"}, []vault.Header{app}, "ops",
			HumanAuth{Headers: []vault.Header{app, {Name: "Authorization", Value: "Basic b3BzOnB3"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logins atomic.Int32
			svc := putAuthRester(t, humanServer(t, &logins), tc.placement, tc.headers)
			got, err := svc.HumanAuth("root-secret", authFor(tc.user, false))
			if err != nil {
				t.Fatalf("HumanAuth: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestHumanAuthReusesTheCachedToken(t *testing.T) {
	var logins atomic.Int32
	svc := putAuthRester(t, humanServer(t, &logins), vault.TokenPlacement{Kind: vault.PlacementHeader, Name: "Authorization", Prefix: "Bearer "}, nil)
	if _, err := svc.HumanRequest("root-secret", HumanCall{Rester: "test-rester", Environment: vault.DefaultEnvironment, User: "alice", Method: "GET", Path: "/api/echo"}); err != nil {
		t.Fatalf("HumanRequest: %v", err)
	}
	got, err := svc.HumanAuth("root-secret", authFor("alice", false))
	if err != nil {
		t.Fatalf("HumanAuth: %v", err)
	}
	if want := []vault.Header{{Name: "Authorization", Value: "Bearer tok1"}}; !reflect.DeepEqual(got.Headers, want) {
		t.Errorf("headers %+v, want %+v", got.Headers, want)
	}
	if n := logins.Load(); n != 1 {
		t.Errorf("logins = %d, want 1", n)
	}
}

func TestHumanAuthNoUserAndRefusals(t *testing.T) {
	var logins atomic.Int32
	app := vault.Header{Name: "X-App", Value: "lemon"}
	svc := putAuthRester(t, humanServer(t, &logins), vault.TokenPlacement{Kind: vault.PlacementHeader, Name: "Authorization", Prefix: "Bearer "}, []vault.Header{app})

	got, err := svc.HumanAuth("root-secret", authFor("", true))
	if err != nil {
		t.Fatalf("HumanAuth as no user: %v", err)
	}
	if want := (HumanAuth{Headers: []vault.Header{app}}); !reflect.DeepEqual(got, want) || logins.Load() != 0 {
		t.Errorf("no user: got %+v with %d logins, want %+v and none", got, logins.Load(), want)
	}
	// The gatekeeper counts an auth failure toward the admin limiter, so a wrong passphrase must read as one.
	if _, err := svc.HumanAuth("wrong", authFor("alice", false)); !vault.IsAuthFailure(err) {
		t.Errorf("wrong passphrase: err = %v, want an auth failure", err)
	}
	if _, err := svc.HumanAuth("root-secret", authFor("nobody", false)); err == nil {
		t.Error("an unknown user was accepted")
	}
}
