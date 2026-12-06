// Command shoppr runs the shared shopping list web app.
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
	_ "time/tzdata" // The Raspberry Pi image may lack zoneinfo.

	"github.com/karatekaneen/shoppr/internal/store"
	"github.com/karatekaneen/shoppr/internal/web"
)

func main() {
	if err := run(); err != nil {
		slog.Error("shoppr stopped", "err", err)
		os.Exit(1)
	}
}

// config is read from environment variables, see README.md.
type config struct {
	addr         string
	dbPath       string
	baseURL      string
	googleID     string
	googleSecret string
	allowed      []string
	devUser      string
	timezone     string
	pushContact  string
	backup       bool
	logLevel     slog.Level
	logJSON      bool
}

func loadConfig() (config, error) {
	cfg := config{
		addr:         env("SHOPPR_ADDR", "127.0.0.1:8080"),
		dbPath:       env("SHOPPR_DB", "shoppr.db"),
		baseURL:      env("SHOPPR_BASE_URL", "http://localhost:8080"),
		googleID:     os.Getenv("SHOPPR_GOOGLE_CLIENT_ID"),
		googleSecret: os.Getenv("SHOPPR_GOOGLE_CLIENT_SECRET"),
		devUser:      os.Getenv("SHOPPR_DEV_USER"),
		timezone:     env("SHOPPR_TIMEZONE", "Europe/Stockholm"),
		pushContact:  os.Getenv("SHOPPR_PUSH_CONTACT"),
		logJSON:      os.Getenv("SHOPPR_LOG_FORMAT") == "json",
	}
	switch v := env("SHOPPR_BACKUP_BEFORE_MIGRATE", "true"); v {
	case "true":
		cfg.backup = true
	case "false":
		cfg.backup = false
	default:
		return config{}, fmt.Errorf("SHOPPR_BACKUP_BEFORE_MIGRATE: want true or false, got %q", v)
	}
	for email := range strings.SplitSeq(os.Getenv("SHOPPR_ALLOWED_EMAILS"), ",") {
		if email = strings.TrimSpace(email); email != "" {
			cfg.allowed = append(cfg.allowed, email)
		}
	}
	if err := cfg.logLevel.UnmarshalText([]byte(env("SHOPPR_LOG_LEVEL", "info"))); err != nil {
		return config{}, fmt.Errorf("SHOPPR_LOG_LEVEL: %w", err)
	}
	if (cfg.googleID == "") != (cfg.googleSecret == "") {
		return config{}, errors.New("set both SHOPPR_GOOGLE_CLIENT_ID and SHOPPR_GOOGLE_CLIENT_SECRET")
	}
	return cfg, nil
}

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func run() error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	opts := &slog.HandlerOptions{Level: cfg.logLevel}
	var handler slog.Handler = slog.NewTextHandler(os.Stderr, opts)
	if cfg.logJSON {
		handler = slog.NewJSONHandler(os.Stderr, opts)
	}
	log := slog.New(handler)
	slog.SetDefault(log)

	loc, err := time.LoadLocation(cfg.timezone)
	if err != nil {
		return fmt.Errorf("SHOPPR_TIMEZONE: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	storeOpts := []store.Option{store.WithLogger(log)}
	if !cfg.backup {
		storeOpts = append(storeOpts, store.WithoutBackup())
	}
	st, err := store.Open(ctx, cfg.dbPath, storeOpts...)
	if err != nil {
		return err
	}
	defer st.Close()

	webCfg := web.Config{
		BaseURL:       cfg.baseURL,
		AllowedEmails: cfg.allowed,
		DevUserEmail:  cfg.devUser,
		Location:      loc,
		PushContact:   cfg.pushContact,
	}
	if cfg.googleID != "" {
		webCfg.Google = &web.GoogleConfig{ClientID: cfg.googleID, ClientSecret: cfg.googleSecret}
	}
	srv, err := web.New(webCfg, st, log)
	if err != nil {
		return err
	}
	if cfg.devUser != "" {
		log.Warn("development sign in is enabled", "user", cfg.devUser)
	}

	go cleanupSessions(ctx, st, log)
	go srv.RunReminders(ctx)

	httpServer := &http.Server{
		Addr:              cfg.addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(handler, slog.LevelWarn),
	}
	// Event streams stay open until the client leaves; end them on shutdown.
	httpServer.RegisterOnShutdown(srv.Shutdown)

	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.addr, "base_url", cfg.baseURL)
		errc <- httpServer.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return httpServer.Shutdown(shutdownCtx)
}

// cleanupSessions periodically removes expired sessions.
func cleanupSessions(ctx context.Context, st *store.Store, log *slog.Logger) {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for {
		n, err := st.DeleteExpiredSessions(ctx)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("delete expired sessions", "err", err)
		case n > 0:
			log.Info("deleted expired sessions", "count", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
