// Command server runs Kitchen Hub.
//
//	server          run the app
//	server backup   snapshot the database and exit
//	server openapi  print the API specification and exit
//	server journal [2026-12-30] [18:00] [19:30]
//	                print what people have asked for on a day, today by default, and exit
//	server journal forget-private
//	                delete the words of private talk from the journal and exit
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/JustCreature/cooky/internal/app"
	"github.com/JustCreature/cooky/internal/config"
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

	if command != "" && command != "backup" && args[0] != "journal" {
		return fmt.Errorf("unknown command %q (usage: server [backup|openapi|journal])", command)
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	switch {
	case command == "backup":
		return backup(ctx, cfg)
	case command != "":
		return readJournal(os.Stdout, cfg, args[1:])
	}
	conn, err := repo.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	web, err := webui.Handler()
	if err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	kitchen, err := app.New(ctx, cfg, conn, web, time.Now)
	if err != nil {
		return err
	}

	return serve(ctx, stop, cfg.Addr, kitchen)
}

// backup copies the database of a running app, which may be an older version. So it must not migrate it.
func backup(ctx context.Context, cfg config.Config) error {
	conn, err := repo.OpenExisting(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	path, err := service.NewSystem(repo.NewSystem(conn), cfg.BackupDir()).Backup(ctx)
	if err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}

// readJournal only needs the files of the journal, so it also works while the app is running.
func readJournal(out io.Writer, cfg config.Config, args []string) error {
	book := app.NewJournal(cfg, time.Now)
	if slices.Equal(args, []string{"forget-private"}) {
		count, err := book.ForgetPrivate()
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(out, "The words of %d private events are gone. JOURNAL_PRIVATE=false stops writing them down.\n", count)
		return err
	}
	day := ""
	if len(args) > 0 && !strings.Contains(args[0], ":") { // the first time can come without a day
		day, args = args[0], args[1:]
	}
	if len(args) > 2 {
		return errors.New("usage: server journal [2026-12-30] [18:00] [19:30], or server journal forget-private")
	}
	times := append(args, "", "")
	return book.Print(out, day, times[0], times[1])
}

// serve runs until ctx ends or the port fails. Then it calls stop, which ends all other work of the kitchen.
func serve(ctx context.Context, stop context.CancelFunc, addr string, kitchen *app.App) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           kitchen.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       time.Minute, // a photo from a phone with a slow connection
		IdleTimeout:       2 * time.Minute,
		// No WriteTimeout: /api/events responses stay open.
	}
	srv.RegisterOnShutdown(kitchen.Hub.Close)

	background := make(chan struct{})
	go func() {
		defer close(background)
		kitchen.Run(ctx)
	}()
	defer func() { // the database closes after this
		stop()
		<-background
		kitchen.Journal.Close()
	}()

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
