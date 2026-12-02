package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ForbiddenR/snotes/internal/auth"
	"github.com/ForbiddenR/snotes/internal/config"
	"github.com/ForbiddenR/snotes/internal/httpapi"
	"github.com/ForbiddenR/snotes/internal/search"
	"github.com/ForbiddenR/snotes/internal/storage"
)

var (
	totpURI = flag.Bool("totp-uri", false, "generate the totp uri")
)

func main() {
	if err := run(); err != nil {
		slog.Error("snotes", "error", err)
		os.Exit(1)
	}
}

func run() error {
	flag.Parse()
	entroll := *totpURI

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	if entroll && cfg.Auth.Mode != "totp" {
		return errors.New("totp-uri requires SNOTES_AUTH_TYPE=totp")
	}

	var account *auth.Service
	if cfg.Auth.Mode == "password" || cfg.Auth.Mode == "totp" {
		account, err = auth.New(cfg.Auth)
		if err != nil {
			return fmt.Errorf("initialize authentication: %w", err)
		}
	}

	if entroll {
		uri, err := account.EnrollmentURI()
		if err != nil {
			return fmt.Errorf("generate TOTP enrollment URI: %w", err)
		}
		_, err = fmt.Fprintln(os.Stdout, uri)
		return err
	}

	return serve(cfg, account)
}

func serve(cfg config.Config, account *auth.Service) (retErr error) {
	store, err := storage.Open(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("open data directory: %w", err)
	}
	defer func() { retErr = errors.Join(retErr, store.Close()) }()

	index, err := search.New(store)
	if err != nil {
		return fmt.Errorf("initialize search index: %w", err)
	}

	var frontend fs.FS
	if cfg.FrontendDir != "" {
		frontend = os.DirFS(cfg.FrontendDir)
	}

	var handler *httpapi.Server
	if account == nil {
		handler, err = httpapi.New(cfg.Http, frontend, nil, store, store, index)
	} else {
		handler, err = httpapi.New(cfg.Http, frontend, account, store, store, index)
	}
	if err != nil {
		return fmt.Errorf("initialize HTTP routes: %w", err)
	}

	return listenAndServe(cfg.ListenAddr, handler)
}

func listenAndServe(address string, handler http.Handler) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", address, err)
	}

	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
	}

	done := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
			done <- err
		}
	}()

	slog.Info("snotes listeing", "address", listener.Addr().String())

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		return errors.Join(err, server.Close(), <-done)
	}

	return <-done
}
