// Package app owns the lifecycle of the crawler: it receives the validated
// configuration, the logger and the scheduled crawl operation, and runs the
// operation until the context ends.
package app

import (
	"context"
	"log/slog"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/config"
)

// Scheduler is the periodic crawl operation the app runs. It is declared here
// so the app test can use a fake without timers or a database.
// *scheduler.Scheduler implements it.
type Scheduler interface {
	Run(ctx context.Context) error
}

// App ties the configuration, the logger and the scheduler together.
type App struct {
	cfg       config.Config
	logger    *slog.Logger
	scheduler Scheduler
}

// New returns an App. It only stores its dependencies; nothing runs until Run
// is called.
func New(cfg config.Config, logger *slog.Logger, sched Scheduler) *App {
	return &App{cfg: cfg, logger: logger, scheduler: sched}
}

// Run logs the start, runs the scheduler until the context ends and logs the
// stop. The scheduler owns the crawl loop and the shutdown wait, so a
// cancelled context is a clean stop.
func (a *App) Run(ctx context.Context) error {
	a.logger.Info("news scraper starting",
		"env", a.cfg.App.Env,
		"interval", a.cfg.Scheduler.Interval,
	)

	if err := a.scheduler.Run(ctx); err != nil {
		if eris.Is(err, context.Canceled) {
			a.logger.Info("news scraper stopping")

			return nil
		}

		return eris.Wrap(err, "run scheduler")
	}

	a.logger.Info("news scraper stopping")

	return nil
}
