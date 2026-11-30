package extract

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rotisserie/eris"
	"github.com/temoto/robotstxt"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

const (
	// robotsPath is the only path requested when checking rules.
	robotsPath = "/robots.txt"
	// robotsMaxBodyBytes keeps a hostile or broken robots file from consuming
	// unbounded memory. It is much larger than any real file.
	robotsMaxBodyBytes = 512 * 1024
	// robotsFailureTTL is how long an unavailable file is remembered. A 5xx or
	// network error disallows for that window instead of hammering the host.
	robotsFailureTTL = 5 * time.Minute
)

// robotsEntry is one cached robots.txt decision. Data is set for a parsed file;
// otherwise allowAll decides for a cached 404, 410 or unavailable file.
type robotsEntry struct {
	data      *robotstxt.RobotsData
	allowAll  bool
	expiresAt time.Time
}

// allows reports whether the cached rules permit a path, using the wildcard
// group because the crawler sends a browser User-Agent rather than a product
// token.
func (e robotsEntry) allows(path string) bool {
	if e.data != nil {
		return e.data.TestAgent(path, "*")
	}

	return e.allowAll
}

// allowed checks the page's host robots.txt rules. A disallowed path returns
// domain.ErrRobotsDisallowed wrapped with the page URL. The page itself is not
// requested here.
func (c *Client) allowed(ctx context.Context, pageURL string) error {
	parsed, err := parsePageURL(pageURL)
	if err != nil {
		return err
	}

	return c.allowedParsed(ctx, parsed)
}

// allowedParsed is the parsed form of allowed, so Extract can validate once
// and still check the same URL.
func (c *Client) allowedParsed(ctx context.Context, parsed *url.URL) error {
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Host)
	entry, err := c.robotsFor(ctx, scheme+"://"+host, scheme, host)
	if err != nil {
		return err
	}

	path := parsed.EscapedPath()
	if path == "" {
		path = "/"
	}
	if parsed.RawQuery != "" {
		path += "?" + parsed.RawQuery
	}

	if entry.allows(path) {
		return nil
	}

	return eris.Wrapf(domain.ErrRobotsDisallowed, "fetch article page %s", displayURL(parsed.String()))
}

// robotsFor returns a cached entry or loads one, sharing a single request per
// host among concurrent callers.
func (c *Client) robotsFor(ctx context.Context, key, scheme, host string) (robotsEntry, error) {
	if entry, ok := c.cachedRobots(key); ok {
		return entry, nil
	}

	value, err, _ := c.robotsGroup.Do(key, func() (any, error) {
		if entry, ok := c.cachedRobots(key); ok {
			return entry, nil
		}

		entry, err := c.fetchRobots(ctx, scheme, host)
		if err != nil {
			return nil, err
		}
		c.storeRobots(key, entry)

		return entry, nil
	})
	if err != nil {
		return robotsEntry{}, err
	}

	entry, ok := value.(robotsEntry)
	if !ok {
		return robotsEntry{}, eris.New("unexpected robots cache value")
	}

	return entry, nil
}

// cachedRobots returns an entry that has not expired. An expired entry is
// dropped so the next caller fetches a fresh file.
func (c *Client) cachedRobots(key string) (robotsEntry, bool) {
	c.robotsMu.Lock()
	defer c.robotsMu.Unlock()

	entry, ok := c.robotsCache[key]
	if !ok {
		return robotsEntry{}, false
	}
	if !c.now().Before(entry.expiresAt) {
		delete(c.robotsCache, key)
		return robotsEntry{}, false
	}

	return entry, true
}

func (c *Client) storeRobots(key string, entry robotsEntry) {
	c.robotsMu.Lock()
	defer c.robotsMu.Unlock()

	c.robotsCache[key] = entry
}

// fetchRobots loads one robots.txt and converts every outcome into a decision:
// only a cancelled context is an error, because caching a cancellation would
// hide the retry from the next caller.
func (c *Client) fetchRobots(ctx context.Context, scheme, host string) (robotsEntry, error) {
	robotsURL := url.URL{Scheme: scheme, Host: host, Path: robotsPath}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, robotsURL.String(), nil)
	if err != nil {
		return robotsEntry{}, eris.Wrapf(err, "build robots request for %s", robotsURL.String())
	}
	req.Header.Set("User-Agent", userAgent)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return robotsEntry{}, ctx.Err()
		}

		return c.robotsFailure(), nil
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	switch {
	case resp.StatusCode >= http.StatusOK && resp.StatusCode < http.StatusMultipleChoices:
		body, err := readBody(resp.Body, robotsMaxBodyBytes)
		if err != nil {
			if ctx.Err() != nil {
				return robotsEntry{}, ctx.Err()
			}

			return c.robotsFailure(), nil
		}

		data, err := robotstxt.FromBytes(body)
		if err != nil {
			// An unparseable file is unavailable; RFC 9309 lets the crawler
			// proceed rather than treating the host as forbidden.
			return c.robotsAllow(), nil
		}

		return robotsEntry{data: data, expiresAt: c.now().Add(c.robotsCacheTTL)}, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return c.robotsDisallow(), nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return c.robotsAllow(), nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= http.StatusInternalServerError:
		return c.robotsFailure(), nil
	case resp.StatusCode >= http.StatusBadRequest && resp.StatusCode < http.StatusInternalServerError:
		return c.robotsAllow(), nil
	default:
		return c.robotsFailure(), nil
	}
}

func (c *Client) robotsAllow() robotsEntry {
	return robotsEntry{allowAll: true, expiresAt: c.now().Add(c.robotsCacheTTL)}
}

func (c *Client) robotsDisallow() robotsEntry {
	return robotsEntry{allowAll: false, expiresAt: c.now().Add(c.robotsCacheTTL)}
}

func (c *Client) robotsFailure() robotsEntry {
	return robotsEntry{allowAll: false, expiresAt: c.now().Add(robotsFailureTTL)}
}
