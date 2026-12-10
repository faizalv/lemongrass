// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

// Package mailboxhttp serves the local post office's stateless MCP HTTP surface (POST /mcp).
package mailboxhttp

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/ratelimit"
)

const (
	maxFailures   = 30
	failureWindow = time.Minute
	lockout       = time.Minute

	maxBodyBytes = 64 * 1024
)

var errLockedOut = errors.New("mailboxhttp: too many failed attempts, locked out")

type Server struct {
	Store      *mailbox.Store
	PostOffice *mailbox.PostOffice
	// OnUse is told which grant made each authenticated request.
	OnUse func(grantID string, at time.Time)

	limiter *ratelimit.FailureLimiter
	now     func() time.Time
}

func NewServer(store *mailbox.Store, po *mailbox.PostOffice) *Server {
	return &Server{
		Store:      store,
		PostOffice: po,
		limiter:    ratelimit.New(maxFailures, failureWindow, lockout, errLockedOut),
		now:        time.Now,
	}
}

// NewHTTPServer wraps a handler with the timeouts and header limit every mailbox listener uses.
func NewHTTPServer(h http.Handler) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    16 * 1024,
	}
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.Error(w, "mailboxhttp: not found", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "mailboxhttp: method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg, grant, ok := s.authenticate(w, r)
	if !ok {
		return
	}
	s.serveMCP(w, r, cfg, grant)
}

func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (mailbox.Config, mailbox.Grant, bool) {
	if err := s.limiter.Check(); err != nil {
		http.Error(w, err.Error(), http.StatusTooManyRequests)
		return mailbox.Config{}, mailbox.Grant{}, false
	}
	cfg, err := s.Store.Config()
	if err != nil {
		log.Printf("mailboxhttp: %v", err)
		http.Error(w, "mailboxhttp: internal error", http.StatusInternalServerError)
		return mailbox.Config{}, mailbox.Grant{}, false
	}
	_ = s.PostOffice.ReconcileConfig(cfg)
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	found = found && strings.EqualFold(scheme, "Bearer")
	now := s.now()
	grant, ok := mailbox.Authenticate(cfg, strings.TrimSpace(token), now)
	if !found || !ok {
		s.limiter.RecordFailure()
		w.Header().Set("WWW-Authenticate", `Bearer realm="lgrass mailbox"`)
		http.Error(w, "mailboxhttp: unauthorized", http.StatusUnauthorized)
		return mailbox.Config{}, mailbox.Grant{}, false
	}
	if s.OnUse != nil {
		s.OnUse(grant.ID, now)
	}
	if addr := clientAddr(r); addr != "" {
		s.PostOffice.RecordClientAddr(grant.ID, addr)
	}
	return cfg, grant, true
}

func clientAddr(r *http.Request) string {
	if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
		return cf
	}
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		first, _, _ := strings.Cut(xff, ",")
		if s := strings.TrimSpace(first); s != "" {
			return s
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	return r.RemoteAddr
}
