// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package restergate

import (
	"net/http"
	"strings"

	"github.com/faizalv/lemongrass/internal/vault"
)

// HumanAuthRequest names whose auth the Rester Client wants, to write a request out as a command
// that runs without the vault.
type HumanAuthRequest struct {
	Rester      string `json:"rester"`
	Environment string `json:"environment"`
	User        string `json:"user"`
	NoUser      bool   `json:"no_user,omitempty"`
}

// HumanAuth is what the vault adds to a call beyond the human's own headers: the rester's headers,
// then the user's credential in its placement, as a header or a query parameter.
type HumanAuth struct {
	Headers []vault.Header `json:"headers"`
	Query   []vault.Header `json:"query,omitempty"`
}

// HumanAuth hands the human the live credential a call as req's user would carry, logging in when
// no token is cached, the same as a send. Only the passphrase holder reaches it, never a channel,
// since the vault keeps credentials from models, not from the human who owns them.
func (g *Gate) HumanAuth(rootSecret string, req HumanAuthRequest) (HumanAuth, error) {
	rester, err := g.vault.ResolveRester(rootSecret, req.Rester, req.Environment)
	if err != nil {
		return HumanAuth{}, err
	}
	auth := HumanAuth{Headers: append([]vault.Header{}, rester.Headers...)}
	if req.NoUser {
		return auth, nil
	}
	userName, err := resolveUser(rester, req.User)
	if err != nil {
		return HumanAuth{}, err
	}
	user, err := findResterUser(rester, userName)
	if err != nil {
		return HumanAuth{}, err
	}
	placement := rester.TokenPlacement
	var token string
	if user.BasicAuth {
		placement = vault.BasicPlacement()
		token = basicCredential(user)
	} else {
		token, _, err = g.obtainToken(humanOwner(req.Rester, req.Environment), rester, userName)
		if err != nil {
			return HumanAuth{}, err
		}
	}

	// Mirrors injectToken on top of setHeaders. The vault refuses a rester header named like the
	// token header, so only a cookie can meet one, and it joins the rester's Cookie header.
	switch placement.Kind {
	case vault.PlacementHeader:
		auth.Headers = append(auth.Headers, vault.Header{Name: placement.Name, Value: placement.Prefix + token})
	case vault.PlacementCookie:
		cookie := (&http.Cookie{Name: placement.Name, Value: token}).String()
		for i, h := range auth.Headers {
			if strings.EqualFold(h.Name, "Cookie") {
				auth.Headers[i].Value = h.Value + "; " + cookie
				return auth, nil
			}
		}
		auth.Headers = append(auth.Headers, vault.Header{Name: "Cookie", Value: cookie})
	case vault.PlacementQuery:
		auth.Query = []vault.Header{{Name: placement.Name, Value: token}}
	}
	return auth, nil
}
