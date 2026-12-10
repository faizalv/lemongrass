// SPDX-License-Identifier: MPL-2.0
// Copyright (C) 2026 The Lemongrass Authors

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/faizalv/lemongrass/internal/config"
	"github.com/faizalv/lemongrass/internal/ipc"
	"github.com/faizalv/lemongrass/internal/link"
	"github.com/faizalv/lemongrass/internal/linksvc"
	"github.com/faizalv/lemongrass/internal/privfs"
	"github.com/faizalv/lemongrass/internal/project"
)

func cmdLink(args []string) {
	if len(args) == 0 || args[0] != "run" {
		fmt.Fprintln(os.Stderr, "usage: lgrassd link run")
		os.Exit(1)
	}
	if err := privfs.MkdirAll(config.Dir()); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	svc, err := linksvc.NewService(link.ConfigPath(), link.StatePath(), project.List)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}

	sockPath := linksvc.SocketPath()
	l, err := ipc.Listen(sockPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	defer l.Close()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		svc.Run(ctx)
		close(done)
	}()
	go func() {
		<-ctx.Done()
		l.Close()
	}()

	fmt.Printf("lgrassd link: listening on %s\n", sockPath)
	if err := svc.Serve(l); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
	<-done
}
