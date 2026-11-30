package extract

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const robotsAllowAll = "User-agent: *\nAllow: /\n"

type recordingServer struct {
	server *httptest.Server
	mu     sync.Mutex
	paths  []string
}

func newRecordingServer(t *testing.T, handler http.HandlerFunc) *recordingServer {
	t.Helper()

	recorder := &recordingServer{}
	recorder.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorder.mu.Lock()
		recorder.paths = append(recorder.paths, r.URL.RequestURI())
		recorder.mu.Unlock()

		handler(w, r)
	}))
	t.Cleanup(recorder.server.Close)

	return recorder
}

func (s *recordingServer) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return append([]string(nil), s.paths...)
}

func (s *recordingServer) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.paths = nil
}

func TestExtractFullFlowReusesRobotsCache(t *testing.T) {
	t.Parallel()

	full := readFixture(t, "article_full.html")
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			_, _ = w.Write([]byte(robotsAllowAll))
		case "/article":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(full)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	client := testClient(t, Options{RetryAttempts: 3, RetryBaseDelay: time.Millisecond})
	ctx := context.Background()

	text, err := client.Extract(ctx, server.server.URL+"/article", "")
	if err != nil {
		t.Fatalf("Extract() returned error: %v", err)
	}
	if !strings.Contains(text, "Paragraf pertama") || !strings.Contains(text, "Paragraf keempat") {
		t.Fatalf("text is missing article paragraphs:\n%s", text)
	}
	if strings.Contains(text, "Iklan") || strings.Contains(text, "Sidebar") {
		t.Fatalf("text still contains boilerplate:\n%s", text)
	}

	paths := server.snapshot()
	if len(paths) != 2 || paths[0] != "/robots.txt" || paths[1] != "/article" {
		t.Fatalf("requests = %v, want robots.txt then article", paths)
	}

	server.reset()

	if _, err := client.Extract(ctx, server.server.URL+"/article", ""); err != nil {
		t.Fatalf("second Extract() returned error: %v", err)
	}
	paths = server.snapshot()
	if len(paths) != 1 || paths[0] != "/article" {
		t.Fatalf("second requests = %v, want only the article from the robots cache", paths)
	}
}

func TestExtractStopsAtRobotsDisallow(t *testing.T) {
	t.Parallel()

	var pageRequests atomic.Int32
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte("User-agent: *\nDisallow: /private\n"))
			return
		}

		pageRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	})

	client := testClient(t, Options{RetryAttempts: 3, RetryBaseDelay: time.Millisecond})

	_, err := client.Extract(context.Background(), server.server.URL+"/private/article", "")
	if err == nil {
		t.Fatal("Extract() returned nil error for a disallowed page")
	}
	if !eris.Is(err, domain.ErrRobotsDisallowed) {
		t.Fatalf("error = %q, want domain.ErrRobotsDisallowed", err)
	}
	if got := pageRequests.Load(); got != 0 {
		t.Fatalf("page requests = %d, want 0 when robots disallows", got)
	}

	paths := server.snapshot()
	if len(paths) != 1 || paths[0] != "/robots.txt" {
		t.Fatalf("requests = %v, want only robots.txt", paths)
	}
}

func TestExtractRetriesServerErrors(t *testing.T) {
	t.Parallel()

	full := readFixture(t, "article_full.html")
	var pageRequests atomic.Int32
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		if pageRequests.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(full)
	})

	sleeper := &recordingSleeper{}
	client := testClient(t, Options{
		RetryAttempts:  3,
		RetryBaseDelay: time.Millisecond,
		Sleep:          sleeper.sleep,
		Jitter:         func(wait time.Duration) time.Duration { return wait },
	})

	text, err := client.Extract(context.Background(), server.server.URL+"/article", "")
	if err != nil {
		t.Fatalf("Extract() returned error: %v", err)
	}
	if !strings.Contains(text, "Paragraf pertama") {
		t.Fatalf("text is missing the article body:\n%s", text)
	}
	if got := pageRequests.Load(); got != 3 {
		t.Fatalf("page requests = %d, want 3", got)
	}
	if len(sleeper.waits) != 2 {
		t.Fatalf("waits = %v, want two retries", sleeper.waits)
	}
}

func TestExtractDoesNotRetryNotFound(t *testing.T) {
	t.Parallel()

	var pageRequests atomic.Int32
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		pageRequests.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})

	sleeper := &recordingSleeper{}
	client := testClient(t, Options{
		RetryAttempts:  3,
		RetryBaseDelay: time.Millisecond,
		Sleep:          sleeper.sleep,
	})

	_, err := client.Extract(context.Background(), server.server.URL+"/missing", "")
	if err == nil {
		t.Fatal("Extract() returned nil error for a 404 page")
	}

	var status *statusError
	if !errors.As(err, &status) || status.code != http.StatusNotFound {
		t.Fatalf("error = %v, want a statusError with 404", err)
	}
	if got := pageRequests.Load(); got != 1 {
		t.Fatalf("page requests = %d, want 1 (no retry)", got)
	}
	if len(sleeper.waits) != 0 {
		t.Fatalf("waits = %v, want none for a permanent status", sleeper.waits)
	}
}

func TestExtractOversizedPage(t *testing.T) {
	t.Parallel()

	full := readFixture(t, "article_full.html")
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(full)
	})

	client := testClient(t, Options{MaxBodyBytes: 64})

	_, err := client.Extract(context.Background(), server.server.URL+"/article", "")
	if !eris.Is(err, domain.ErrResponseTooLarge) {
		t.Fatalf("error = %v, want domain.ErrResponseTooLarge", err)
	}
}

func TestExtractRejectsUnsupportedContent(t *testing.T) {
	t.Parallel()

	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("not an article"))
	})

	_, err := testClient(t, Options{}).Extract(context.Background(), server.server.URL+"/article", "")
	if !eris.Is(err, domain.ErrUnsupportedContent) {
		t.Fatalf("error = %v, want domain.ErrUnsupportedContent", err)
	}
}

func TestExtractScriptOnlyPage(t *testing.T) {
	t.Parallel()

	empty := readFixture(t, "article_empty.html")
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(empty)
	})

	_, err := testClient(t, Options{}).Extract(context.Background(), server.server.URL+"/empty", "")
	if !eris.Is(err, domain.ErrNoContent) {
		t.Fatalf("error = %v, want domain.ErrNoContent", err)
	}
}

func TestExtractWindows1252Page(t *testing.T) {
	t.Parallel()

	data := readFixture(t, "article_windows1252.html")
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=windows-1252")
		_, _ = w.Write(data)
	})

	text, err := testClient(t, Options{}).Extract(context.Background(), server.server.URL+"/article", "")
	if err != nil {
		t.Fatalf("Extract() returned error: %v", err)
	}
	if !strings.Contains(text, "Café") || !strings.Contains(text, "déjà vu") {
		t.Fatalf("text was not decoded from Windows-1252:\n%s", text)
	}
}

func TestExtractPassesSelector(t *testing.T) {
	t.Parallel()

	body := []byte(`<html><body><div class="body"><p>Satu</p><p>Dua</p></div><aside>Aside</aside></body></html>`)
	server := newRecordingServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			_, _ = w.Write([]byte(robotsAllowAll))
			return
		}

		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write(body)
	})

	text, err := testClient(t, Options{}).Extract(context.Background(), server.server.URL+"/article", ".body")
	if err != nil {
		t.Fatalf("Extract() returned error: %v", err)
	}
	if text != "Satu\n\nDua" {
		t.Fatalf("text = %q, want only the selected element", text)
	}
}

func TestExtractInvalidURL(t *testing.T) {
	t.Parallel()

	client := testClient(t, Options{})

	for _, raw := range []string{"", "/relative", "ftp://article.example/a", "https:///path"} {
		_, err := client.Extract(context.Background(), raw, "")
		if err == nil {
			t.Fatalf("Extract(%q) returned nil error", raw)
		}
		if !eris.Is(err, domain.ErrInvalidURL) {
			t.Fatalf("Extract(%q) error = %v, want domain.ErrInvalidURL", raw, err)
		}
	}
}
