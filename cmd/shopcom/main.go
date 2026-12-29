// Command shopcom is the Shopcom server.
//
//	shopcom              serves the app
//	shopcom healthcheck  exits with 0 if the server on this machine is healthy
//
// Package config lists the settings, which come from the environment.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
	_ "time/tzdata" // the container has no time zones of its own

	"github.com/Marcowich0/Shopcom/internal/api"
	"github.com/Marcowich0/Shopcom/internal/app"
	"github.com/Marcowich0/Shopcom/internal/auth"
	"github.com/Marcowich0/Shopcom/internal/config"
	"github.com/Marcowich0/Shopcom/internal/store"
	"github.com/Marcowich0/Shopcom/web"
)

// revision is the commit this was built from. The Docker build sets it, since it has no
// .git to read it from.
var revision string

func main() {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	var err error
	switch command {
	case "serve":
		err = serve()
	case "healthcheck":
		err = healthcheck()
	default:
		err = fmt.Errorf("unknown command %q: use serve or healthcheck", command)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "shopcom:", err)
		os.Exit(1)
	}
}

func builtFrom() string {
	if revision != "" {
		return revision
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return "development"
}

func serve() error {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("the configuration is not right:\n%w", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, cfg.Data)
	if err != nil {
		return err
	}
	defer db.Close()
	var google *auth.Google
	if cfg.GoogleClientID != "" {
		google = auth.NewGoogle(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.GoogleEmail, nil)
	}
	door, err := auth.New(ctx, auth.Options{Store: db, PlainHTTP: cfg.PlainHTTP, Google: google}, cfg.InitialPassword)
	if err != nil {
		return err
	}
	var access *auth.Access
	if cfg.AccessTeam != "" {
		access = auth.NewAccess(cfg.AccessTeam, cfg.AccessAudience, log, nil)
		go access.Prepare(ctx)
	} else {
		log.Info("Cloudflare Access is switched off: only its own login protects Shopcom", "google", google != nil)
		if google == nil && !cfg.PlainHTTP && cfg.ClientIPHeader == "" {
			log.Warn("SHOPCOM_CLIENT_IP_HEADER is not set: behind a proxy, a stranger who guesses passwords makes everyone wait")
		}
	}

	a := app.New(app.Options{
		Store: db, Internet: internet(cfg, db, log), Log: log, Location: cfg.Location, Version: builtFrom(),
	})
	if err := a.Start(ctx); err != nil {
		return err
	}
	handler, err := api.New(api.Options{App: a, Auth: door, Access: access, ClientIPHeader: cfg.ClientIPHeader, Web: web.Files(), Log: log, Revision: builtFrom()})
	if err != nil {
		a.Close()
		return err
	}
	server := &http.Server{
		Addr:              cfg.Address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      80 * time.Second, // adding a link waits for a shop
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    64 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	failed := make(chan error, 1)
	go func() { failed <- server.ListenAndServe() }()
	log.Info("Shopcom is running", "address", cfg.Address, "revision", builtFrom())

	select {
	case err = <-failed:
	case <-ctx.Done():
		log.Info("stopping")
	}
	stop() // a second Ctrl-C ends it at once
	// The app stops first: requests that wait for a shop then end quickly.
	a.Close()
	end, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if e := server.Shutdown(end); err == nil {
		err = e
	}
	if errors.Is(err, http.ErrServerClosed) {
		err = nil
	}
	return err
}

func healthcheck() error {
	address, err := config.Local(os.Getenv)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := client.Get("http://" + address + "/api/health")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}
