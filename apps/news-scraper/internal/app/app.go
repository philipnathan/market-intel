// Package app owns the lifecycle of the crawler: it receives the validated
// configuration and the logger, and runs until the context is cancelled.
package app

import (
	"context"
	"log/slog"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
)

// App ties the configuration and the logger together. Repositories and
// services are added when the milestones that need them start.
type App struct {
	cfg    config.Config
	logger *slog.Logger
}

// New returns an App. It only stores its dependencies; nothing runs until Run
// is called.
func New(cfg config.Config, logger *slog.Logger) *App {
	return &App{cfg: cfg, logger: logger}
}

// Run logs the start, waits for the context to be cancelled and logs the
// shutdown. A cancellation is a clean stop, so it returns nil; errors from
// future work are returned wrapped with eris.
func (a *App) Run(ctx context.Context) error {
	a.logger.Info("news scraper starting", "env", a.cfg.App.Env)

	<-ctx.Done()

	a.logger.Info("news scraper stopping")

	return nil
}
