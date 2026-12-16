// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package vault

import (
	"strings"
	"testing"
)

// mixedRester is multiEnvRester plus a basic auth user beside its login and token users.
func mixedRester() Rester {
	r := multiEnvRester()
	r.Users = append(r.Users, ResterUser{
		Name:         "ops",
		Fields:       map[string]string{"username": "ops", "password": "pw"},
		Environments: []string{"local", "staging"},
		Overrides:    map[string]UserOverride{"staging": {Fields: map[string]string{"password": "staging-pw"}}},
		BasicAuth:    true,
	})
	return r
}

func TestValidateBasicAuthUser(t *testing.T) {
	if err := mixedRester().Validate(); err != nil {
		t.Fatalf("a rester mixing login, token and basic auth users = %v, want it valid", err)
	}
	last := func(r *Rester) *ResterUser { return &r.Users[len(r.Users)-1] }
	cases := []struct {
		name string
		edit func(r *Rester)
		want string
	}{
		{"token on a basic user", func(r *Rester) { last(r).Token = "t" }, `user "ops" uses basic auth`},
		{"override token on a basic user", func(r *Rester) {
			last(r).Overrides["staging"] = UserOverride{Token: "t"}
		}, `user "ops" uses basic auth`},
		{"shared authorization header", func(r *Rester) {
			r.API.TokenPlacement = TokenPlacement{Kind: PlacementHeader, Name: "X-Token"}
			r.API.Headers = []Header{{Name: "Authorization", Value: "x"}}
		}, "carries the basic auth users' username and password"},
		{"environment authorization header", func(r *Rester) {
			r.API.TokenPlacement = TokenPlacement{Kind: PlacementQuery, Name: "key"}
			r.Environments[2].Headers = []Header{{Name: "authorization", Value: "x"}}
		}, `environment "prod": the "authorization" header carries the basic auth users' username and password, so it cannot be set here`},
	}
	for _, c := range cases {
		r := mixedRester()
		c.edit(&r)
		err := r.Validate()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Validate = %v, want an error containing %q", c.name, err, c.want)
		}
	}

	noBasic := multiEnvRester()
	noBasic.API.TokenPlacement = TokenPlacement{Kind: PlacementHeader, Name: "X-Token"}
	noBasic.API.Headers = []Header{{Name: "Authorization", Value: "x"}}
	if err := noBasic.Validate(); err != nil {
		t.Errorf("an Authorization header on a rester with no basic auth user = %v, want it allowed", err)
	}
}

func TestCanUseBasicAuthUser(t *testing.T) {
	r := mixedRester()
	r.API.LoginEndpoint = ""
	ops := r.Users[len(r.Users)-1]
	if !r.CanUse(TypeAPI, "local", ops) {
		t.Error("a basic auth user with a username = unusable on the api side, want usable with no login endpoint")
	}
	if r.CanUse(TypeAPI, "local", r.Users[0]) {
		t.Error("a login user = usable with no login endpoint, want unusable")
	}
	ops.Fields = map[string]string{"password": "pw"}
	if r.CanUse(TypeAPI, "local", ops) {
		t.Error("a basic auth user with no username field = usable, want unusable")
	}
	if !r.CanUse(TypeWeb, "local", r.Users[len(r.Users)-1]) {
		t.Error("a basic auth user carrying the fields the web login types = unusable on the web side, want usable")
	}
}

func TestResolveKeepsBasicAuthPerUser(t *testing.T) {
	got, err := mixedRester().resolve("staging", TypeAPI)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got.TokenPlacement.Prefix != "Bearer " {
		t.Errorf("placement = %+v, want the rester's own, since basic auth is per user", got.TokenPlacement)
	}
	for _, u := range got.Users {
		if u.Name != "ops" {
			if u.BasicAuth {
				t.Errorf("user %q resolved as basic auth, want only ops", u.Name)
			}
			continue
		}
		if !u.BasicAuth || u.Fields["password"] != "staging-pw" {
			t.Errorf("ops resolved as BasicAuth %v password %q, want true and the staging override", u.BasicAuth, u.Fields["password"])
		}
		return
	}
	t.Error("ops is missing from the resolved users")
}
