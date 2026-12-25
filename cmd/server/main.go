// Command server runs Kitchen Hub.
//
//	server          run the app
//	server backup   snapshot the database and exit
//	server openapi  print the API specification and exit
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/JustCreature/cooky/internal/config"
	"github.com/JustCreature/cooky/internal/events"
	"github.com/JustCreature/cooky/internal/handler"
	"github.com/JustCreature/cooky/internal/repo"
	"github.com/JustCreature/cooky/internal/service"
	"github.com/JustCreature/cooky/internal/webui"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	stop()
	if err != nil {
		slog.Error("exiting", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	command := strings.Join(args, " ")
	if command == "openapi" {
		spec, err := handler.Spec()
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(spec)
		return err
	}

	cfg := config.Load()
	conn, err := repo.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	system := service.NewSystem(repo.NewSystem(conn), cfg.BackupDir())

	switch command {
	case "":
		web, err := webui.Handler()
		if err != nil {
			return err
		}
		return serve(ctx, cfg.Addr, handler.Deps{System: system, Hub: events.NewHub(), Web: web})
	case "backup":
		path, err := system.Backup(ctx)
		if err != nil {
			return err
		}
		fmt.Println(path)
		return nil
	default:
		return fmt.Errorf("unknown command %q (usage: server [backup|openapi])", command)
	}
}

func serve(ctx context.Context, addr string, deps handler.Deps) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler.New(deps),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       time.Minute, // a photo from a phone with a slow connection
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: /api/events responses stay open.
	}
	srv.RegisterOnShutdown(deps.Hub.Close)

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()
	slog.Info("listening", "url", "http://"+addr)

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	slog.Info("shutting down")
	timeout, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(timeout); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
