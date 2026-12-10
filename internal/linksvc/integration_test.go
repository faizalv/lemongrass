// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package linksvc

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/project"
)

// TestAgainstLocalSankastenLinkBinary exercises lgrassd link against a real local sankasten-link
// server when the sibling repo and LINK_TEST_DATABASE_URL are available, skipping cleanly in CI.
func TestAgainstLocalSankastenLinkBinary(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("LINK_TEST_DATABASE_URL"))
	if dsn == "" {
		t.Skip("LINK_TEST_DATABASE_URL not set; skipping live local sankasten-link server test")
	}
	siblingDir := filepath.Clean(filepath.Join("..", "..", "..", "sankasten-link"))
	if _, err := os.Stat(filepath.Join(siblingDir, "cmd", "sankasten-link", "main.go")); err != nil {
		t.Skipf("sibling sankasten-link repo absent at %s", siblingDir)
	}

	tmpDir := t.TempDir()
	binPath := filepath.Join(tmpDir, "sankasten-link-bin")
	build := exec.Command("go", "build", "-o", binPath, "./cmd/sankasten-link")
	build.Dir = siblingDir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building sankasten-link: %v\n%s", err, out)
	}

	keyPath := filepath.Join(tmpDir, "server.key")
	if out, err := exec.Command(binPath, "keygen", "--out", keyPath).CombinedOutput(); err != nil {
		t.Fatalf("keygen: %v\n%s", err, out)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dataDir := filepath.Join(tmpDir, "data")
	os.MkdirAll(dataDir, 0o700)
	srvCmd := exec.CommandContext(ctx, binPath, "serve",
		"--listen", addr,
		"--host", addr,
		"--db", dsn,
		"--data-dir", dataDir,
		"--key-file", keyPath,
	)
	if err := srvCmd.Start(); err != nil {
		t.Fatalf("starting sankasten-link serve: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = srvCmd.Wait()
	})

	serverURL := "http://" + addr
	cl := link.NewClient(serverURL)
	waitUntil(t, 10*time.Second, "sankasten-link healthz", func() bool {
		return cl.Health(context.Background()) == nil
	})

	invOut, err := exec.Command(binPath, "invite", "--db", dsn, "--email", "test-a@example.com", "--name", "Test A").CombinedOutput()
	if err != nil {
		t.Fatalf("invite: %v\n%s", err, invOut)
	}
	var code string
	for field := range strings.FieldsSeq(string(invOut)) {
		if link.ValidID(field) {
			code = field
			break
		}
	}
	if code == "" {
		t.Fatalf("could not parse invite code from output:\n%s", invOut)
	}

	proj := project.Project{ID: "p-live", Name: "live-demo", Path: t.TempDir()}
	dev := startDaemon(t, proj, "github.com/acme/live-demo")
	dev.callOK(t, map[string]any{
		"op":          "join",
		"invite_code": code,
		"device_name": "test-machine",
		"server_url":  serverURL,
	})
	waitUntil(t, 5*time.Second, "live WS connected", func() bool {
		return dev.svc.Status().Connected
	})
}
