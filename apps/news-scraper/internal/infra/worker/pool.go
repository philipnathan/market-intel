package worker

import (
	"context"
	"errors"
	"sync"

	"golang.org/x/sync/errgroup"
)

// Pool runs a known number of jobs with a fixed concurrency limit.
type Pool struct {
	limit int
}

// New returns a Pool that runs at most limit jobs at once. A limit below one is
// treated as one, so a bad setting cannot stall a crawl.
func New(limit int) *Pool {
	if limit < 1 {
		limit = 1
	}

	return &Pool{limit: limit}
}

// Do runs job once for every index from 0 to count-1, with at most the pool's
// limit running at once, and returns after the last job finished.
//
// A failing job does not cancel the others: every index still gets its chance
// and the errors are joined in the returned error. The caller's context is the
// only way to stop the batch. Once it is cancelled, jobs that have not started
// do not start, running jobs are waited for, and the context error is returned.
//
// Do keeps no state between calls, so one Pool is safe to share. Each call has
// its own limit, which lets every source run its own article fan-out through
// the same pool.
func (p *Pool) Do(ctx context.Context, count int, job func(context.Context, int) error) error {
	if count < 0 {
		count = 0
	}

	var group errgroup.Group
	group.SetLimit(p.limit)

	var (
		mu   sync.Mutex
		errs []error
	)

	for index := 0; index < count; index++ {
		if ctx.Err() != nil {
			break
		}

		group.Go(func() error {
			if err := ctx.Err(); err != nil {
				return nil
			}
			if err := job(ctx, index); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}

			return nil
		})
	}

	_ = group.Wait()

	if err := ctx.Err(); err != nil {
		return err
	}

	return errors.Join(errs...)
}
