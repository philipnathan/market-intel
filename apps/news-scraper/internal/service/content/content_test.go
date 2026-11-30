package content

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

type extractCall struct {
	pageURL  string
	selector string
}

type fakeExtractor struct {
	results map[string]string
	errs    map[string]error
	calls   []extractCall
}

func (f *fakeExtractor) Extract(_ context.Context, pageURL, selector string) (string, error) {
	f.calls = append(f.calls, extractCall{pageURL: pageURL, selector: selector})

	if err, ok := f.errs[pageURL]; ok {
		return "", err
	}

	return f.results[pageURL], nil
}

func newItem(url, content string) domain.FeedItem {
	return domain.FeedItem{
		URL:          url,
		CanonicalURL: url,
		Title:        "Judul",
		Content:      content,
	}
}

func TestResolvePolicy(t *testing.T) {
	t.Parallel()

	pageFailure := eris.New("page failed")
	longPage := "halaman yang lebih panjang"
	feed20 := strings.Repeat("f", 20)

	summaryItem := newItem("https://article.example/summary", "")
	summaryItem.Summary = "Ringkasan yang tidak boleh menjadi content"

	tests := []struct {
		name      string
		item      domain.FeedItem
		threshold int
		pageText  string
		pageErr   error
		selector  string
		want      string
		wantErr   error
		wantCalls int
	}{
		{
			name:      "substantial feed skips page",
			item:      newItem("https://article.example/a", strings.Repeat("feed ", 4)),
			threshold: 10,
			pageText:  "halaman",
			selector:  "article",
			want:      "feed feed feed feed",
			wantCalls: 0,
		},
		{
			name:      "below threshold downloads page",
			item:      newItem("https://article.example/b", "pendek"),
			threshold: 10,
			pageText:  longPage,
			selector:  "article",
			want:      longPage,
			wantCalls: 1,
		},
		{
			name:      "shorter page keeps feed",
			item:      newItem("https://article.example/c", feed20),
			threshold: 100,
			pageText:  "halaman",
			selector:  "",
			want:      feed20,
			wantCalls: 1,
		},
		{
			name:      "equal page keeps feed",
			item:      newItem("https://article.example/d", "1234567890"),
			threshold: 100,
			pageText:  "abcdefghij",
			want:      "1234567890",
			wantCalls: 1,
		},
		{
			name:      "empty page falls back to feed",
			item:      newItem("https://article.example/e", "feed pendek"),
			threshold: 100,
			pageText:  "",
			want:      "feed pendek",
			wantCalls: 1,
		},
		{
			name:      "page error falls back to feed",
			item:      newItem("https://article.example/f", "feed pendek"),
			threshold: 100,
			pageErr:   pageFailure,
			want:      "feed pendek",
			wantCalls: 1,
		},
		{
			name:      "no fallback keeps page error",
			item:      newItem("https://article.example/g", ""),
			threshold: 10,
			pageErr:   pageFailure,
			wantErr:   pageFailure,
			wantCalls: 1,
		},
		{
			name:      "no fallback keeps robots error",
			item:      newItem("https://article.example/h", ""),
			threshold: 10,
			pageErr:   domain.ErrRobotsDisallowed,
			wantErr:   domain.ErrRobotsDisallowed,
			wantCalls: 1,
		},
		{
			name:      "summary is not content",
			item:      summaryItem,
			threshold: 10,
			wantErr:   domain.ErrNoContent,
			wantCalls: 1,
		},
		{
			name:      "empty canonical skips fetch",
			item:      newItem("", "feed pendek"),
			threshold: 10,
			pageText:  longPage,
			want:      "feed pendek",
			wantCalls: 0,
		},
		{
			name:      "empty canonical and empty feed",
			item:      newItem("", ""),
			threshold: 10,
			wantErr:   domain.ErrNoContent,
			wantCalls: 0,
		},
		{
			name:      "counts runes not bytes",
			item:      newItem("https://article.example/i", strings.Repeat("é", 8)),
			threshold: 10,
			pageText:  longPage,
			want:      longPage,
			wantCalls: 1,
		},
		{
			name:      "zero threshold always downloads",
			item:      newItem("https://article.example/j", "ada konten"),
			threshold: 0,
			pageText:  longPage,
			want:      longPage,
			wantCalls: 1,
		},
		{
			name:      "feed HTML becomes text",
			item:      newItem("https://article.example/k", "<p>Satu</p><p>Dua</p>"),
			threshold: 3,
			pageText:  "halaman",
			want:      "Satu\n\nDua",
			wantCalls: 0,
		},
		{
			name:      "empty feed lets page win",
			item:      newItem("https://article.example/l", ""),
			threshold: 100,
			pageText:  "halaman",
			want:      "halaman",
			wantCalls: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			fake := &fakeExtractor{
				results: map[string]string{tt.item.CanonicalURL: tt.pageText},
				errs:    make(map[string]error),
			}
			if tt.pageErr != nil {
				fake.errs[tt.item.CanonicalURL] = tt.pageErr
			}

			resolver := New(fake, tt.threshold)
			got, err := resolver.Resolve(context.Background(), tt.item, tt.selector)

			if tt.wantErr != nil {
				if err == nil {
					t.Fatalf("Resolve() returned nil error, want %v", tt.wantErr)
				}
				if !eris.Is(err, tt.wantErr) {
					t.Fatalf("error = %q, want %v in the chain", err, tt.wantErr)
				}
				if got != "" {
					t.Fatalf("text = %q, want empty on error", got)
				}
			} else {
				if err != nil {
					t.Fatalf("Resolve() returned error: %v", err)
				}
				if got != tt.want {
					t.Fatalf("text = %q, want %q", got, tt.want)
				}
			}

			if len(fake.calls) != tt.wantCalls {
				t.Fatalf("page calls = %d, want %d", len(fake.calls), tt.wantCalls)
			}
			for _, call := range fake.calls {
				if call.pageURL != tt.item.CanonicalURL {
					t.Fatalf("page url = %q, want %q", call.pageURL, tt.item.CanonicalURL)
				}
				if call.selector != tt.selector {
					t.Fatalf("selector = %q, want %q", call.selector, tt.selector)
				}
			}
		})
	}
}

func TestResolveStopsOnCancelledContext(t *testing.T) {
	t.Parallel()

	fake := &fakeExtractor{results: map[string]string{"https://article.example/a": "halaman"}}
	resolver := New(fake, 10)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := resolver.Resolve(ctx, newItem("https://article.example/a", "pendek"), "article")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("page calls = %d, want none after cancellation", len(fake.calls))
	}
}

func TestResolveBatchIsolatesFailures(t *testing.T) {
	t.Parallel()

	feedOnly := strings.Repeat("A", 30)
	fake := &fakeExtractor{
		results: map[string]string{
			"https://article.example/b": "Halaman B yang cukup panjang",
			"https://article.example/d": "Halaman D",
		},
		errs: map[string]error{
			"https://article.example/c": domain.ErrRobotsDisallowed,
		},
	}
	resolver := New(fake, 20)

	items := []domain.FeedItem{
		newItem("https://article.example/a", feedOnly),
		newItem("https://article.example/b", ""),
		newItem("https://article.example/c", ""),
		newItem("https://article.example/d", "pendek"),
	}

	texts := make([]string, len(items))
	errs := make([]error, len(items))
	for i, item := range items {
		texts[i], errs[i] = resolver.Resolve(context.Background(), item, "")
	}

	if len(fake.calls) != 3 {
		t.Fatalf("page calls = %d, want 3 (the feed-only item must not fetch)", len(fake.calls))
	}
	if texts[0] != feedOnly {
		t.Fatalf("item a text = %q, want the feed content", texts[0])
	}
	if errs[0] != nil || errs[1] != nil || errs[3] != nil {
		t.Fatalf("unexpected errors: %v / %v / %v", errs[0], errs[1], errs[3])
	}
	if !eris.Is(errs[2], domain.ErrRobotsDisallowed) {
		t.Fatalf("item c error = %v, want ErrRobotsDisallowed", errs[2])
	}
	if !strings.Contains(texts[1], "Halaman B") {
		t.Fatalf("item b text = %q, want the page text", texts[1])
	}
	if !strings.Contains(texts[3], "Halaman D") {
		t.Fatalf("item d text = %q, want the page text", texts[3])
	}
}
