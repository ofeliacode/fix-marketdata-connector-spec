// Command connector runs the FIX 4.4 market-data connector: it connects to a
// liquidity provider, normalises market data, publishes to NATS, and serves a
// REST admin API.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/rs/zerolog"

	"github.com/ofeliacode/fix-marketdata-connector-spec/config"
	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/admin"
	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/fix"
	"github.com/ofeliacode/fix-marketdata-connector-spec/internal/pipeline"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		// Logger not yet configured; use a bootstrap logger.
		boot := zerolog.New(os.Stderr).With().Timestamp().Logger()
		boot.Fatal().Err(err).Msg("load config")
	}

	log := newLogger(cfg.LogLevel)

	publisher, err := pipeline.New(cfg.NATS.URL, cfg.NATS.SubjectPrefix, log)
	if err != nil {
		log.Fatal().Err(err).Msg("init publisher")
	}
	defer publisher.Close()

	app, err := fix.NewApplication(cfg.FIX, publisher, log)
	if err != nil {
		log.Fatal().Err(err).Msg("init fix application")
	}

	if cfg.AutoConnect {
		if err := app.Connect(); err != nil {
			log.Error().Err(err).Msg("auto-connect failed")
		}
	}

	adminSrv := admin.New(cfg.Admin.Addr, app, log)
	go func() {
		if err := adminSrv.Start(); err != nil {
			log.Fatal().Err(err).Msg("admin server")
		}
	}()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	log.Info().Msg("shutdown signal received")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := adminSrv.Shutdown(shutdownCtx); err != nil {
		log.Error().Err(err).Msg("admin shutdown")
	}
	if err := app.Disconnect(); err != nil {
		log.Error().Err(err).Msg("fix disconnect")
	}

	log.Info().Msg("shutdown complete")
}

// newLogger builds a zerolog logger at the configured level.
func newLogger(level string) zerolog.Logger {
	lvl, err := zerolog.ParseLevel(level)
	if err != nil {
		lvl = zerolog.InfoLevel
	}
	return zerolog.New(os.Stderr).
		Level(lvl).
		With().
		Timestamp().
		Str("service", "fix-marketdata-connector").
		Logger()
}
