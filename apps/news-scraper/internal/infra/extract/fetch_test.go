package extract

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const testTimeout = 5 * time.Second

func testClient(t *testing.T, opts Options) *Client {
	t.Helper()

	if opts.Timeout == 0 {
		opts.Timeout = testTimeout
	}
	if opts.MaxBodyBytes == 0 {
		opts.MaxBodyBytes = 1 << 20
	}

	return New(opts)
}

func TestFetchReturnsHTMLPageAndSendsHeaders(t *testing.T) {
	t.Parallel()

	var received http.Header
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = r.Header.Clone()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body><p>Halo</p></body></html>"))
	}))
	defer server.Close()

	got, err := testClient(t, Options{}).fetch(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("fetch() returned error: %v", err)
	}

	if string(got.body) != "<html><body><p>Halo</p></body></html>" {
		t.Fatalf("body = %q, want the served HTML", got.body)
	}
	if got.finalURL != server.URL {
		t.Fatalf("finalURL = %q, want %q", got.finalURL, server.URL)
	}
	if got.mediaType != "text/html" {
		t.Fatalf("mediaType = %q, want text/html", got.mediaType)
	}
	if ua := received.Get("User-Agent"); ua != userAgent {
		t.Fatalf("User-Agent = %q, want the browser constant", ua)
	}
	if accept := received.Get("Accept"); accept != acceptHeader {
		t.Fatalf("Accept = %q, want %q", accept, acceptHeader)
	}
}

func TestFetchStatusErrors(t *testing.T) {
	t.Parallel()

	for _, code := range []int{
		http.StatusNoContent,
		http.StatusForbidden,
		http.StatusNotFound,
		http.StatusGone,
		http.StatusRequestTimeout,
		http.StatusTooEarly,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusServiceUnavailable,
	} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if code == http.StatusTooManyRequests {
					w.Header().Set("Retry-After", "3")
				}
				w.WriteHeader(code)
			}))
			defer server.Close()

			_, err := testClient(t, Options{}).fetch(context.Background(), server.URL)
			if err == nil {
				t.Fatalf("fetch() returned no error for status %d", code)
			}

			var status *statusError
			if !errors.As(err, &status) {
				t.Fatalf("error = %q, want a statusError", err)
			}
			if status.code != code {
				t.Fatalf("status code = %d, want %d", status.code, code)
			}
			if !strings.Contains(err.Error(), strconv.Itoa(code)) {
				t.Fatalf("error = %q, want it to name status %d", err, code)
			}
			if !strings.Contains(err.Error(), server.URL) {
				t.Fatalf("error = %q, want it to name the page URL", err)
			}
			if code == http.StatusTooManyRequests && status.retryAfter != "3" {
				t.Fatalf("Retry-After = %q, want 3", status.retryAfter)
			}
		})
	}
}

func TestFetchFollowsRedirectAndUsesFinalURL(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/article", http.StatusFound)
	})
	mux.HandleFunc("/article", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body><p>Artikel</p></body></html>"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	got, err := testClient(t, Options{}).fetch(context.Background(), server.URL+"/start")
	if err != nil {
		t.Fatalf("fetch() returned error: %v", err)
	}
	if got.finalURL != server.URL+"/article" {
		t.Fatalf("finalURL = %q, want %q", got.finalURL, server.URL+"/article")
	}
}

func TestFetchRejectsUnsupportedContent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		contentType string
	}{
		{name: "plain text", contentType: "text/plain; charset=utf-8"},
		{name: "json", contentType: "application/json"},
		{name: "malformed", contentType: "text"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				_, _ = w.Write([]byte("not an article"))
			}))
			defer server.Close()

			_, err := testClient(t, Options{}).fetch(context.Background(), server.URL)
			if err == nil {
				t.Fatal("fetch() returned no error for a non-HTML response")
			}
			if !eris.Is(err, domain.ErrUnsupportedContent) {
				t.Fatalf("error = %q, want domain.ErrUnsupportedContent", err)
			}
		})
	}
}

func TestFetchRejectsNonHTMLAfterRedirect(t *testing.T) {
	t.Parallel()

	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/file.pdf", http.StatusFound)
	})
	mux.HandleFunc("/file.pdf", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/pdf")
		_, _ = w.Write([]byte("%PDF-1.7"))
	})
	server := httptest.NewServer(mux)
	defer server.Close()

	_, err := testClient(t, Options{}).fetch(context.Background(), server.URL+"/start")
	if err == nil {
		t.Fatal("fetch() returned no error for a redirect to a PDF")
	}
	if !eris.Is(err, domain.ErrUnsupportedContent) {
		t.Fatalf("error = %q, want domain.ErrUnsupportedContent", err)
	}
}

func TestFetchAcceptsMissingContentType(t *testing.T) {
	t.Parallel()

	body := &trackingBody{Reader: strings.NewReader("<html><body><p>Tanpa tipe</p></body></html>")}
	client := testClient(t, Options{
		Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusOK,
				Status:     "200 OK",
				Header:     make(http.Header),
				Body:       body,
				Request:    r,
			}, nil
		})},
	})

	got, err := client.fetch(context.Background(), "https://article.example/page")
	if err != nil {
		t.Fatalf("fetch() returned error: %v", err)
	}
	if got.mediaType != "" {
		t.Fatalf("mediaType = %q, want empty for a missing header", got.mediaType)
	}
	if string(got.body) != "<html><body><p>Tanpa tipe</p></body></html>" {
		t.Fatalf("body = %q, want the served HTML", got.body)
	}
}

func TestFetchDecodesWindows1252(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=windows-1252")
		_, _ = w.Write([]byte("<html><body><p>Caf\xe9</p></body></html>"))
	}))
	defer server.Close()

	got, err := testClient(t, Options{}).fetch(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("fetch() returned error: %v", err)
	}
	if !strings.Contains(string(got.body), "Café") {
		t.Fatalf("body = %q, want the decoded Café", got.body)
	}
}

func TestFetchResponseTooLarge(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer server.Close()

	_, err := testClient(t, Options{MaxBodyBytes: 4}).fetch(context.Background(), server.URL)
	if err == nil {
		t.Fatal("fetch() returned no error for an oversized page")
	}
	if !eris.Is(err, domain.ErrResponseTooLarge) {
		t.Fatalf("error = %q, want domain.ErrResponseTooLarge", err)
	}
}

func TestFetchWithCancelledContext(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := testClient(t, Options{}).fetch(ctx, server.URL)
	if err == nil {
		t.Fatal("fetch() returned no error with a cancelled context")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %q, want it to wrap context.Canceled", err)
	}
}

func TestFetchTransportError(t *testing.T) {
	t.Parallel()

	wantErr := eris.New("connection refused")
	client := testClient(t, Options{
		Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return nil, wantErr
		})},
	})

	_, err := client.fetch(context.Background(), "https://article.example/page")
	if err == nil {
		t.Fatal("fetch() returned no error for a transport failure")
	}
	if !eris.Is(err, wantErr) {
		t.Fatalf("error = %q, want it to wrap the transport error", err)
	}
}

func TestFetchStopsAfterRedirectLimit(t *testing.T) {
	t.Parallel()

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+"/next", http.StatusFound)
	}))
	defer server.Close()

	_, err := testClient(t, Options{}).fetch(context.Background(), server.URL)
	if err == nil {
		t.Fatal("fetch() followed an endless redirect chain")
	}
	if !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("error = %q, want a redirect message", err)
	}
}

func TestFetchErrorDoesNotLeakCredentials(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	withCredentials := strings.Replace(server.URL, "http://", "http://user:secret@", 1)

	_, err := testClient(t, Options{}).fetch(context.Background(), withCredentials)
	if err == nil {
		t.Fatal("fetch() returned no error, want a status error")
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
		name        string
		status      int
		contentType string
		body        string
		max         int64
		wantStatus  int
		wantErr     error
	}{
		{
			name:        "page returned",
			status:      http.StatusOK,
			contentType: "text/html",
			body:        "<html><body><p>ok</p></body></html>",
			max:         1024,
		},
		{
			name:       "no content",
			status:     http.StatusNoContent,
			max:        1024,
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "forbidden",
			status:     http.StatusForbidden,
			max:        1024,
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "server error",
			status:     http.StatusInternalServerError,
			max:        1024,
			wantStatus: http.StatusInternalServerError,
		},
		{
			name:        "response too large",
			status:      http.StatusOK,
			contentType: "text/html",
			body:        "0123456789",
			max:         4,
			wantErr:     domain.ErrResponseTooLarge,
		},
		{
			name:        "unsupported content",
			status:      http.StatusOK,
			contentType: "text/plain",
			body:        "plain",
			max:         1024,
			wantErr:     domain.ErrUnsupportedContent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			body := &trackingBody{Reader: strings.NewReader(tt.body)}
			header := make(http.Header)
			if tt.contentType != "" {
				header.Set("Content-Type", tt.contentType)
			}
			client := testClient(t, Options{
				MaxBodyBytes: tt.max,
				Client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: tt.status,
						Status:     strconv.Itoa(tt.status) + " " + http.StatusText(tt.status),
						Header:     header,
						Body:       body,
						Request:    r,
					}, nil
				})},
			})

			_, err := client.fetch(context.Background(), "https://article.example/page")
			if !body.closed {
				t.Fatal("response body was not closed")
			}

			if tt.wantStatus != 0 {
				var status *statusError
				if !errors.As(err, &status) || status.code != tt.wantStatus {
					t.Fatalf("error = %v, want status %d", err, tt.wantStatus)
				}
				return
			}
			if tt.wantErr != nil {
				if !eris.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("fetch() returned error: %v", err)
			}
		})
	}
}

func TestDisplayURLHidesCredentials(t *testing.T) {
	t.Parallel()

	if got := displayURL("https://user:secret@article.example/page?x=1"); strings.Contains(got, "secret") {
		t.Fatalf("displayURL() = %q, want the credentials removed", got)
	}
}
