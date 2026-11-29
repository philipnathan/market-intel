package feed

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const testTimeout = 5 * time.Second

func TestFetchSendsConditionalRequestAndReturnsBody(t *testing.T) {
	t.Parallel()

	var received http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.Header().Set("ETag", `"version-2"`)
		w.Header().Set("Last-Modified", "Wed, 21 Oct 2026 07:28:00 GMT")
		_, _ = w.Write([]byte("<rss/>"))
	}))
	defer server.Close()

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1 << 20})
	got, err := client.Fetch(context.Background(), Request{
		URL:          server.URL,
		ETag:         `"version-1"`,
		LastModified: "Tue, 20 Oct 2026 07:28:00 GMT",
	})
	if err != nil {
		t.Fatalf("Fetch() returned error: %v", err)
	}

	if got.NotModified {
		t.Fatal("Fetch() reported not modified, want a body")
	}
	if string(got.Body) != "<rss/>" {
		t.Fatalf("body = %q, want %q", got.Body, "<rss/>")
	}
	if got.ETag != `"version-2"` || got.LastModified != "Wed, 21 Oct 2026 07:28:00 GMT" {
		t.Fatalf("validators = %q / %q, want the response headers", got.ETag, got.LastModified)
	}

	if ua := received.Get("User-Agent"); ua != userAgent {
		t.Fatalf("User-Agent = %q, want the browser constant", ua)
	}
	if accept := received.Get("Accept"); !strings.Contains(accept, "application/rss+xml") || !strings.Contains(accept, "application/atom+xml") {
		t.Fatalf("Accept = %q, want the feed media types", accept)
	}
	if ifNoneMatch := received.Get("If-None-Match"); ifNoneMatch != `"version-1"` {
		t.Fatalf("If-None-Match = %q, want %q", ifNoneMatch, `"version-1"`)
	}
	if ifModified := received.Get("If-Modified-Since"); ifModified != "Tue, 20 Oct 2026 07:28:00 GMT" {
		t.Fatalf("If-Modified-Since = %q, want the stored value", ifModified)
	}
}

func TestFetchOmitsAbsentConditionalHeaders(t *testing.T) {
	t.Parallel()

	var received http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
	}))
	defer server.Close()

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1024})
	if _, err := client.Fetch(context.Background(), Request{URL: server.URL}); err != nil {
		t.Fatalf("Fetch() returned error: %v", err)
	}

	if value := received.Get("If-None-Match"); value != "" {
		t.Fatalf("If-None-Match = %q, want it absent", value)
	}
	if value := received.Get("If-Modified-Since"); value != "" {
		t.Fatalf("If-Modified-Since = %q, want it absent", value)
	}
}

func TestFetchNotModified(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		etag         string
		lastModified string
		wantETag     string
		wantModified string
	}{
		{
			name:         "falls back to the request validators",
			etag:         `"stored-etag"`,
			lastModified: "stored-date",
			wantETag:     `"stored-etag"`,
			wantModified: "stored-date",
		},
		{
			name:         "prefers validators sent with the response",
			etag:         `"response-etag"`,
			lastModified: "response-date",
			wantETag:     `"response-etag"`,
			wantModified: "response-date",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.etag != "" {
					w.Header().Set("ETag", tt.etag)
				}
				if tt.lastModified != "" {
					w.Header().Set("Last-Modified", tt.lastModified)
				}
				w.WriteHeader(http.StatusNotModified)
			}))
			defer server.Close()

			client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1024})
			got, err := client.Fetch(context.Background(), Request{
				URL:          server.URL,
				ETag:         `"stored-etag"`,
				LastModified: "stored-date",
			})
			if err != nil {
				t.Fatalf("Fetch() returned error: %v", err)
			}
			if !got.NotModified {
				t.Fatal("NotModified = false, want true")
			}
			if len(got.Body) != 0 {
				t.Fatalf("body = %q, want it empty for a 304", got.Body)
			}
			if got.ETag != tt.wantETag || got.LastModified != tt.wantModified {
				t.Fatalf("validators = %q / %q, want %q / %q", got.ETag, got.LastModified, tt.wantETag, tt.wantModified)
			}
		})
	}
}

func TestFetchUnexpectedStatus(t *testing.T) {
	t.Parallel()

	for _, code := range []int{http.StatusForbidden, http.StatusNotFound, http.StatusInternalServerError} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(code)
			}))
			defer server.Close()

			client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1024})
			_, err := client.Fetch(context.Background(), Request{URL: server.URL})
			if err == nil {
				t.Fatalf("Fetch() returned no error for status %d", code)
			}
			if !strings.Contains(err.Error(), strconv.Itoa(code)) {
				t.Fatalf("error = %q, want it to name status %d", err, code)
			}
			if !strings.Contains(err.Error(), server.URL) {
				t.Fatalf("error = %q, want it to name the feed URL", err)
			}
		})
	}
}

func TestFetchResponseTooLarge(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer server.Close()

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 4})
	got, err := client.Fetch(context.Background(), Request{URL: server.URL})
	if err == nil {
		t.Fatalf("Fetch() returned %d bytes, want an error", len(got.Body))
	}
	if !eris.Is(err, domain.ErrResponseTooLarge) {
		t.Fatalf("error = %q, want it to match domain.ErrResponseTooLarge", err)
	}
}

func TestFetchStopsAfterRedirectLimit(t *testing.T) {
	t.Parallel()

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+"/next", http.StatusFound)
	}))
	defer server.Close()

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1024})
	_, err := client.Fetch(context.Background(), Request{URL: server.URL})
	if err == nil {
		t.Fatal("Fetch() followed an endless redirect chain")
	}
	if !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("error = %q, want a redirect message", err)
	}
}

func TestFetchWithCancelledContext(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1024})
	_, err := client.Fetch(ctx, Request{URL: server.URL})
	if err == nil {
		t.Fatal("Fetch() returned no error with a cancelled context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %q, want it to wrap context.Canceled", err)
	}
}

func TestFetchErrorDoesNotLeakCredentials(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	withCredentials := strings.Replace(server.URL, "http://", "http://user:secret@", 1)

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1024})
	_, err := client.Fetch(context.Background(), Request{URL: withCredentials})
	if err == nil {
		t.Fatal("Fetch() returned no error, want a status error")
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaks the password: %v", err)
	}
}

// trackingBody records whether the client closed it.
type trackingBody struct {
	io.Reader
	closed bool
}

func (b *trackingBody) Close() error {
	b.closed = true
	return nil
}

// roundTripFunc lets a test answer a request without a server.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestFetchClosesBodyOnEveryPath(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		status int
		body   string
		max    int64
	}{
		{name: "body returned", status: http.StatusOK, body: "<rss/>", max: 1024},
		{name: "not modified", status: http.StatusNotModified, max: 1024},
		{name: "unexpected status", status: http.StatusInternalServerError, max: 1024},
		{name: "response too large", status: http.StatusOK, body: "0123456789", max: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := &trackingBody{Reader: strings.NewReader(tt.body)}
			client := New(Options{
				MaxBodyBytes: tt.max,
				Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: tt.status,
						Status:     http.StatusText(tt.status),
						Header:     make(http.Header),
						Body:       body,
						Request:    r,
					}, nil
				})},
			})

			_, err := client.Fetch(context.Background(), Request{URL: "https://feed.example/rss.xml"})
			if tt.status == http.StatusOK && tt.max >= int64(len(tt.body)) && err != nil {
				t.Fatalf("Fetch() returned error: %v", err)
			}
			if !body.closed {
				t.Fatal("response body was not closed")
			}
		})
	}
}

func TestFetchTransportError(t *testing.T) {
	t.Parallel()

	wantErr := eris.New("connection refused")
	client := New(Options{
		MaxBodyBytes: 1024,
		Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, wantErr
		})},
	})

	_, err := client.Fetch(context.Background(), Request{URL: "https://feed.example/rss.xml"})
	if err == nil {
		t.Fatal("Fetch() returned no error for a transport failure")
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("error = %q, want the transport error", err)
	}
}

func TestDisplayURLHidesCredentials(t *testing.T) {
	t.Parallel()

	if got := displayURL("https://user:secret@feed.example/rss.xml?x=1"); strings.Contains(got, "secret") {
		t.Fatalf("displayURL() = %q, want the credentials removed", got)
	}
}

func TestFetchAndParseFixtureThenNotModified(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("testdata", "antara_rss.xml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	const etag = `"fixture-1"`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write(data)
	}))
	defer server.Close()

	client := New(Options{Timeout: testTimeout, MaxBodyBytes: 1 << 20})
	ctx := context.Background()

	first, err := client.Fetch(ctx, Request{URL: server.URL})
	if err != nil {
		t.Fatalf("first Fetch() returned error: %v", err)
	}
	if first.ETag != etag {
		t.Fatalf("ETag = %q, want %q", first.ETag, etag)
	}

	items, err := Parse(server.URL, first.Body)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("parsed %d items, want 2", len(items))
	}

	second, err := client.Fetch(ctx, Request{URL: server.URL, ETag: first.ETag})
	if err != nil {
		t.Fatalf("second Fetch() returned error: %v", err)
	}
	if !second.NotModified {
		t.Fatal("second fetch was not modified, want NotModified")
	}
	if len(second.Body) != 0 {
		t.Fatalf("second body = %d bytes, want none", len(second.Body))
	}
	if second.ETag != etag {
		t.Fatalf("stored ETag = %q, want %q", second.ETag, etag)
	}
}
