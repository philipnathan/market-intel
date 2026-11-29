package feed

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const (
	// userAgent is a plain browser string. Publishers then serve the same feed a
	// reader gets, and the crawler does not need a marker on every request.
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

	acceptHeader = "application/rss+xml, application/atom+xml, application/xml;q=0.9, */*;q=0.8"

	// maxRedirects caps a redirect chain, so a misconfigured feed cannot keep the
	// request alive indefinitely.
	maxRedirects = 5
)

// Options configures a Client.
type Options struct {
	// Timeout is the whole request budget: connect, headers and body.
	Timeout time.Duration
	// MaxBodyBytes caps how much of a response is read.
	MaxBodyBytes int64
	// Client replaces the HTTP client. Only tests set it; production code leaves
	// it nil so New applies Timeout and the redirect limit.
	Client *http.Client
}

// Client fetches feeds. It holds no state between calls and is safe to reuse.
type Client struct {
	httpClient   *http.Client
	maxBodyBytes int64
}

// New returns a Client. It performs no I/O and starts no goroutine; the HTTP
// client it builds carries the timeout and the redirect limit.
func New(opts Options) *Client {
	client := opts.Client
	if client == nil {
		client = &http.Client{
			Timeout: opts.Timeout,
			CheckRedirect: func(_ *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return eris.Errorf("stopped after %d redirects", maxRedirects)
				}
				return nil
			},
		}
	}

	return &Client{httpClient: client, maxBodyBytes: opts.MaxBodyBytes}
}

// Request describes one conditional feed request.
type Request struct {
	// URL is the feed address.
	URL string
	// ETag is the validator stored after the last successful fetch, replayed
	// unchanged through If-None-Match.
	ETag string
	// LastModified is the stored Last-Modified header, replayed unchanged through
	// If-Modified-Since.
	LastModified string
}

// Response is the outcome of a feed request.
type Response struct {
	// NotModified is true when the server answered 304; Body is then empty and
	// the feed must not be parsed again.
	NotModified bool
	// ETag and LastModified are the validators to store: the response headers
	// when present, otherwise the ones the request carried.
	ETag         string
	LastModified string
	// Body is the raw response body for a 200 answer.
	Body []byte
}

// Fetch performs one GET, sending the stored validators so an unchanged feed
// costs a 304 without a body. A 304 is a result, not an error.
func (c *Client) Fetch(ctx context.Context, req Request) (Response, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return Response{}, eris.Wrapf(err, "build feed request for %s", displayURL(req.URL))
	}
	httpReq.Header.Set("User-Agent", userAgent)
	httpReq.Header.Set("Accept", acceptHeader)
	if req.ETag != "" {
		httpReq.Header.Set("If-None-Match", req.ETag)
	}
	if req.LastModified != "" {
		httpReq.Header.Set("If-Modified-Since", req.LastModified)
	}

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return Response{}, eris.Wrapf(err, "fetch feed %s", displayURL(req.URL))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	switch resp.StatusCode {
	case http.StatusOK:
		body, err := c.readBody(resp.Body)
		if err != nil {
			return Response{}, eris.Wrapf(err, "read feed %s", displayURL(req.URL))
		}
		return Response{
			ETag:         resp.Header.Get("ETag"),
			LastModified: resp.Header.Get("Last-Modified"),
			Body:         body,
		}, nil
	case http.StatusNotModified:
		return Response{
			NotModified:  true,
			ETag:         firstNonEmpty(resp.Header.Get("ETag"), req.ETag),
			LastModified: firstNonEmpty(resp.Header.Get("Last-Modified"), req.LastModified),
		}, nil
	default:
		return Response{}, eris.Errorf("fetch feed %s: unexpected status %s", displayURL(req.URL), resp.Status)
	}
}

// readBody reads at most MaxBodyBytes+1 bytes, so an oversized response is
// detected without reading it all into memory or parsing a truncated feed.
func (c *Client) readBody(body io.Reader) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, c.maxBodyBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > c.maxBodyBytes {
		return nil, domain.ErrResponseTooLarge
	}

	return data, nil
}

// displayURL removes any userinfo before a URL is written to an error, so a
// password can never end up in a log line.
func displayURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "feed url"
	}
	parsed.User = nil

	return parsed.String()
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}

	return ""
}
