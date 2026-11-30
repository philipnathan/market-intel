package feed

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestReadReturnsItemsAndValidators(t *testing.T) {
	body := readFeedFixture(t, "antara_rss.xml")

	const (
		etag         = `"v1"`
		lastModified = "Sun, 30 Nov 2026 10:00:00 GMT"
	)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", lastModified)
		w.Header().Set("Content-Type", "application/rss+xml")
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)

	client := New(Options{
		Timeout:      time.Second,
		MaxBodyBytes: int64(len(body)) + 1024,
		Client:       server.Client(),
	})

	result, err := client.Read(context.Background(), server.URL+"/feed.xml", "", "")
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}
	if result.NotModified {
		t.Fatal("NotModified = true, want false")
	}
	if len(result.Items) == 0 {
		t.Fatal("Items is empty, want the fixture's entries")
	}
	if result.ETag != etag {
		t.Fatalf("ETag = %q, want %q", result.ETag, etag)
	}
	if result.LastModified != lastModified {
		t.Fatalf("LastModified = %q, want %q", result.LastModified, lastModified)
	}
}

func TestReadReturnsNotModifiedWithTheRequestValidators(t *testing.T) {
	const (
		etag         = `"v1"`
		lastModified = "Sun, 30 Nov 2026 10:00:00 GMT"
	)

	requests := atomic.Int64{}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if got := r.Header.Get("If-None-Match"); got != etag {
			t.Errorf("If-None-Match = %q, want %q", got, etag)
		}
		if got := r.Header.Get("If-Modified-Since"); got != lastModified {
			t.Errorf("If-Modified-Since = %q, want %q", got, lastModified)
		}
		w.WriteHeader(http.StatusNotModified)
	}))
	t.Cleanup(server.Close)

	client := New(Options{Timeout: time.Second, MaxBodyBytes: 1024, Client: server.Client()})

	result, err := client.Read(context.Background(), server.URL+"/feed.xml", etag, lastModified)
	if err != nil {
		t.Fatalf("Read() error: %v", err)
	}
	if !result.NotModified {
		t.Fatal("NotModified = false, want true")
	}
	if len(result.Items) != 0 {
		t.Fatalf("Items has %d entries, want none", len(result.Items))
	}
	if result.ETag != etag || result.LastModified != lastModified {
		t.Fatalf("validators = %q/%q, want the request's values", result.ETag, result.LastModified)
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want 1", got)
	}
}

func TestReadFailsOnAnUnparseableFeed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte("this is not a feed"))
	}))
	t.Cleanup(server.Close)

	client := New(Options{Timeout: time.Second, MaxBodyBytes: 1024, Client: server.Client()})

	result, err := client.Read(context.Background(), server.URL+"/feed.xml", "", "")
	if err == nil {
		t.Fatal("Read() returned nil error, want a parse error")
	}
	if result.ETag != "" || result.LastModified != "" || result.NotModified || len(result.Items) != 0 {
		t.Fatalf("result = %+v, want the zero value; a broken feed must not yield validators", result)
	}
}

func TestReadFailsOnAFeedHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)

	client := New(Options{Timeout: time.Second, MaxBodyBytes: 1024, Client: server.Client()})

	if _, err := client.Read(context.Background(), server.URL+"/feed.xml", "", ""); err == nil {
		t.Fatal("Read() returned nil error, want the HTTP error")
	}
}

// readFeedFixture returns one synthetic feed from testdata.
func readFeedFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}

	return data
}
