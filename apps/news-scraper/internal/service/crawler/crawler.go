package crawler

import (
	"context"
	"time"

	"github.com/rotisserie/eris"
)

// defaultChunkSize keeps a zero-value Options usable in tests. Production code
// passes the configured value.
const defaultChunkSize = 500

// Service runs the crawl flow for every enabled source.
type Service struct {
	sources      SourceRepository
	articles     ArticleRepository
	feeds        FeedReader
	content      ContentResolver
	limiter      Waiter
	sourcesPool  Runner
	articlesPool Runner
	reporter     Reporter
	chunkSize    int
}

// Options holds the dependencies of a Service. Only what the flow uses is here,
// so a caller cannot pass a whole repository bundle by accident.
type Options struct {
	Sources      SourceRepository
	Articles     ArticleRepository
	Feeds        FeedReader
	Content      ContentResolver
	Limiter      Waiter
	SourcesPool  Runner
	ArticlesPool Runner
	Reporter     Reporter
	ChunkSize    int
}

// New returns a Service. It stores its dependencies, performs no I/O and starts
// nothing. A chunk size below one falls back to the default, so a zero-value
// Options cannot panic the write path.
func New(opts Options) *Service {
	chunkSize := opts.ChunkSize
	if chunkSize < 1 {
		chunkSize = defaultChunkSize
	}

	return &Service{
		sources:      opts.Sources,
		articles:     opts.Articles,
		feeds:        opts.Feeds,
		content:      opts.Content,
		limiter:      opts.Limiter,
		sourcesPool:  opts.SourcesPool,
		articlesPool: opts.ArticlesPool,
		reporter:     opts.Reporter,
		chunkSize:    chunkSize,
	}
}

// CrawlAll crawls every enabled source, one job per source, and returns the
// aggregate result. A failing source or article is reported and counted, never
// returned: one bad feed must not end the crawl. The only errors are a failure
// to list the sources and the caller's cancelled context.
func (s *Service) CrawlAll(ctx context.Context) (CrawlSummary, error) {
	started := time.Now()

	sources, err := s.sources.ListEnabled(ctx)
	if err != nil {
		return CrawlSummary{}, eris.Wrap(err, "list enabled sources")
	}

	results := make([]SourceSummary, len(sources))

	runErr := s.sourcesPool.Do(ctx, len(sources), func(ctx context.Context, index int) error {
		results[index] = s.crawlSource(ctx, sources[index])

		return nil
	})

	summary := CrawlSummary{
		Sources:  len(sources),
		Duration: time.Since(started),
	}
	for _, result := range results {
		if result.Unchanged {
			summary.UnchangedSources++
		}
		if result.Failed {
			summary.FailedSources++
		}
		summary.add(result.Counts)
	}

	if runErr != nil {
		return summary, eris.Wrap(runErr, "crawl sources")
	}

	return summary, nil
}
