package crawler

import (
	"context"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/htmltext"
)

// resolveArticles resolves one item's content with a per-source fan-out. Each
// failure is reported once and does not stop its siblings; the returned
// articles keep feed order. A cancelled context drops the partial batch, so the
// next crawl can retry it.
func (s *Service) resolveArticles(
	ctx context.Context,
	source domain.Source,
	items []domain.FeedItem,
) ([]domain.Article, int) {
	texts := make([]string, len(items))
	failures := make([]error, len(items))

	runErr := s.articlesPool.Do(ctx, len(items), func(ctx context.Context, index int) error {
		item := items[index]

		if err := s.limiter.Wait(ctx, item.CanonicalURL); err != nil {
			failures[index] = err
			s.reportItemFailure(ctx, source, item, err)

			return nil
		}

		// No source configures a selector yet, so the resolver applies its
		// readability default.
		text, err := s.content.Resolve(ctx, item, "")
		if err != nil {
			failures[index] = err
			s.reportItemFailure(ctx, source, item, err)

			return nil
		}

		texts[index] = text

		return nil
	})

	if runErr != nil || ctx.Err() != nil {
		return nil, 0
	}

	articles := make([]domain.Article, 0, len(items))
	failed := 0

	for index, item := range items {
		if failures[index] != nil {
			failed++
			continue
		}

		articles = append(articles, toArticle(source, item, texts[index]))
	}

	return articles, failed
}

// toArticle copies what the feed provides and adds the source metadata an item
// does not carry. The feed's description is HTML, so the stored summary is
// plain text as well; images contribute no text and their URLs are dropped.
// Category and categorized_at stay nil for the later categorization step.
func toArticle(source domain.Source, item domain.FeedItem, content string) domain.Article {
	return domain.Article{
		SourceID:     source.ID,
		GUID:         item.GUID,
		URL:          item.URL,
		CanonicalURL: item.CanonicalURL,
		Title:        item.Title,
		Author:       item.Author,
		Language:     source.Language,
		Summary:      htmltext.PlainText(item.Summary),
		Content:      content,
		PublishedAt:  item.PublishedAt,
	}
}

// reportItemFailure logs an article-level error once, unless the crawl is
// shutting down.
func (s *Service) reportItemFailure(ctx context.Context, source domain.Source, item domain.FeedItem, err error) {
	if ctx.Err() != nil {
		return
	}

	s.reporter.ItemFailed(source, item, err)
}
