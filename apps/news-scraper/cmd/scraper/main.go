package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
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

// run loads the configuration, opens the database, runs scheduled crawls until
// the context ends and returns. It returns the process exit code: 0 for a clean
// stop or help, 1 for a runtime error and 2 for a usage error.
//
// The crawler takes no flags; it is configured with NEWS_SCRAPER_* variables.
// The flag set exists so a removed flag or a stray argument is reported instead
// of silently changing how the app is configured.
func run(args []string, stderr io.Writer) int {
	flags := flag.NewFlagSet("news-scraper", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(flags.Output(), "usage: news-scraper")
		_, _ = fmt.Fprintln(flags.Output(), "configuration is read from NEWS_SCRAPER_* environment variables")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		_, _ = fmt.Fprintf(stderr, "unexpected arguments: %v\n", flags.Args())
		return 2
	}

	cfg, err := config.Load()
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

	repositories := app.RegisterRepositories(db)
	services := app.RegisterServices(cfg, logger, repositories)

	if err := app.New(cfg, logger, services.Scheduler).Run(ctx); err != nil {
		log.Err(logger, "run news scraper", err)
		return 1
	}

	logger.Info("news scraper stopped")

	return 0
}
