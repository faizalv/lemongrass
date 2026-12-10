// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/faizalv/lemongrass/cmd/lgrass/version"
	"github.com/faizalv/lemongrass/internal/config"
	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/mailbox"
	"github.com/faizalv/lemongrass/internal/mailboxsvc"
	"github.com/faizalv/lemongrass/internal/privfs"
	"github.com/faizalv/lemongrass/internal/project"
)

const mailboxSyncInterval = 15 * time.Second

func cmdMailbox(args []string) {
	if len(args) == 0 || args[0] != "run" {
		fmt.Fprintln(os.Stderr, "usage: lgrassd mailbox run")
		os.Exit(1)
	}
	if err := privfs.MkdirAll(config.Dir()); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	if migrated, err := mailbox.MigrateNodeConfig(config.Dir()); err != nil {
		log.Printf("lgrassd mailbox: migrating node.json: %v", err)
	} else if migrated {
		log.Printf("lgrassd mailbox: migrated node.json to mailbox.json")
	}

	po, err := mailbox.NewPostOffice(mailbox.StatePath(), mailbox.BlobsDir(), project.List)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	sockPath := mailboxsvc.SocketPath()
	l, err := ipc.Listen(sockPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer l.Close()

	svc := mailboxsvc.NewService(
		mailbox.NewStore(mailbox.ConfigPath()),
		po,
		mailboxsvc.DefaultProvider(version.Version),
		project.List,
	)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		svc.Run(ctx, mailboxSyncInterval)
		close(done)
	}()
	go func() {
		<-ctx.Done()
		l.Close()
	}()

	fmt.Printf("lgrassd mailbox: listening on %s\n", sockPath)
	if err := svc.Serve(l); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	<-done
}
