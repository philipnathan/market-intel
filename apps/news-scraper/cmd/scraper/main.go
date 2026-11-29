package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/app"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/log"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

// run parses the flags, loads the configuration and runs the app until a signal
// cancels the context. It returns the process exit code: 0 for a clean stop or
// help, 1 for a runtime error and 2 for a usage error.
func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("news-scraper", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "", "path to the YAML config file")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Err(log.Bootstrap(stderr), "load config", err)
		return 1
	}

	logger := log.New(cfg.Log.Level, cfg.Log.Format, stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := database.Open(ctx, database.Options{
		DSN:          cfg.DB.URL,
		MaxOpenConns: cfg.DB.MaxOpenConns,
		MaxIdleConns: cfg.DB.MaxIdleConns,
	}, logger)
	if err != nil {
		log.Err(logger, "open database", err)
		return 1
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Err(logger, "close database", err)
		}
	}()

	logger.Info("database connected",
		"max_open_conns", cfg.DB.MaxOpenConns,
		"max_idle_conns", cfg.DB.MaxIdleConns,
	)

	if err := app.New(cfg, logger).Run(ctx); err != nil {
		log.Err(logger, "run news scraper", err)
		return 1
	}

	logger.Info("news scraper stopped")

	return 0
}
