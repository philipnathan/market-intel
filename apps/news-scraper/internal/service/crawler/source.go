package crawler

import (
	"context"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// crawlSource runs the whole flow for one source. It never returns an error:
// every failure belongs to this source and is reported and counted, so the
// other sources keep running.
func (s *Service) crawlSource(ctx context.Context, source domain.Source) SourceSummary {
	started := time.Now()
	summary := SourceSummary{Slug: source.Slug, Name: source.Name}

	// finish stamps the duration and returns the current value, so every exit
	// path reports the same timing.
	finish := func() SourceSummary {
		summary.Duration = time.Since(started)

		return summary
	}

	if ctx.Err() != nil {
		summary.Failed = true

		return finish()
	}

	if err := s.limiter.Wait(ctx, source.FeedURL); err != nil {
		summary.Failed = true
		s.reportSourceFailure(ctx, source, eris.Wrap(err, "wait before feed"))

		return finish()
	}

	result, err := s.feeds.Read(ctx, source.FeedURL, source.ETag, source.LastModified)
	if err != nil {
		summary.Failed = true
		s.reportSourceFailure(ctx, source, err)

		return finish()
	}
	if ctx.Err() != nil {
		summary.Failed = true

		return finish()
	}

	if result.NotModified {
		summary.Unchanged = true
		s.saveFetchState(ctx, source, result)
		s.reporter.SourceFinished(finish())

		return summary
	}

	summary.Found = len(result.Items)

	pending, err := s.newItems(ctx, source, result.Items, &summary)
	if err != nil {
		summary.Failed = true
		s.reportSourceFailure(ctx, source, err)

		return finish()
	}
	if ctx.Err() != nil {
		summary.Failed = true

		return finish()
	}

	if len(pending) > 0 {
		articles, failed := s.resolveArticles(ctx, source, pending)
		if ctx.Err() != nil {
			summary.Failed = true

			return finish()
		}

		summary.FailedItems = failed
		summary.Extracted = len(articles)

		s.writeArticles(ctx, source, articles, &summary)
		if ctx.Err() != nil {
			summary.Failed = true

			return finish()
		}
	}

	// Store the validators only after the batch is written. Saving them earlier
	// would make the next crawl answer 304 and lose the items whose query or
	// write failed.
	if summary.FailedWrites == 0 {
		s.saveFetchState(ctx, source, result)
	}

	s.reporter.SourceFinished(finish())

	return summary
}

// newItems drops unusable links, repeated canonical URLs and URLs already
// stored for the source, in that order, keeping feed order.
func (s *Service) newItems(
	ctx context.Context,
	source domain.Source,
	items []domain.FeedItem,
	summary *SourceSummary,
) ([]domain.FeedItem, error) {
	pending := make([]domain.FeedItem, 0, len(items))
	seen := make(map[string]struct{}, len(items))

	for _, item := range items {
		if item.CanonicalURL == "" {
			summary.SkippedInvalid++
			continue
		}
		if _, ok := seen[item.CanonicalURL]; ok {
			summary.SkippedDuplicate++
			continue
		}

		seen[item.CanonicalURL] = struct{}{}
		pending = append(pending, item)
	}

	if len(pending) == 0 {
		return nil, nil
	}

	urls := make([]string, len(pending))
	for index, item := range pending {
		urls[index] = item.CanonicalURL
	}

	stored, err := s.articles.ExistingCanonicalURLs(ctx, source.ID, urls)
	if err != nil {
		return nil, eris.Wrap(err, "filter stored article urls")
	}
	if len(stored) == 0 {
		return pending, nil
	}

	storedSet := make(map[string]struct{}, len(stored))
	for _, url := range stored {
		storedSet[url] = struct{}{}
	}

	fresh := pending[:0]
	for _, item := range pending {
		if _, ok := storedSet[item.CanonicalURL]; ok {
			summary.SkippedExisting++
			continue
		}

		fresh = append(fresh, item)
	}

	return fresh, nil
}

// writeArticles sends the batch in chunks and keeps going after a failed chunk.
// Each call is its own statement and its own transaction, so a partial source
// stays consistent and a re-crawl skips the rows that were already written.
func (s *Service) writeArticles(
	ctx context.Context,
	source domain.Source,
	articles []domain.Article,
	summary *SourceSummary,
) {
	for start := 0; start < len(articles); start += s.chunkSize {
		if ctx.Err() != nil {
			return
		}

		end := min(start+s.chunkSize, len(articles))
		chunk := articles[start:end]

		inserted, err := s.articles.BulkInsert(ctx, chunk)
		if err != nil {
			summary.FailedWrites += len(chunk)
			if ctx.Err() == nil {
				s.reporter.ChunkFailed(source, len(chunk), err)
			}

			continue
		}

		summary.Inserted += inserted
		summary.Conflicted += int64(len(chunk)) - inserted
	}
}

// saveFetchState records the validators and the check time. A failure costs the
// optimization of the next conditional request, not the articles, so it is
// reported and the flow continues.
func (s *Service) saveFetchState(ctx context.Context, source domain.Source, result domain.FeedResult) {
	if ctx.Err() != nil {
		return
	}

	err := s.sources.SaveFetchState(ctx, source.ID, result.ETag, result.LastModified, time.Now().UTC())
	if err != nil && ctx.Err() == nil {
		s.reporter.FetchStateFailed(source, err)
	}
}

// reportSourceFailure logs a source-level error once, unless the crawl is
// shutting down and the error is the cancellation itself.
func (s *Service) reportSourceFailure(ctx context.Context, source domain.Source, err error) {
	if ctx.Err() != nil {
		return
	}

	s.reporter.SourceFailed(source, err)
}
