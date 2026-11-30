package extract

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/rotisserie/eris"
	"golang.org/x/net/html/charset"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// page is one downloaded article response. Body is already decoded to UTF-8;
// FinalURL is the address that answered after redirects, and MediaType is the
// parsed Content-Type (empty when the server sent none).
type page struct {
	body      []byte
	finalURL  string
	mediaType string
}

// statusError carries the response status of a non-200 answer. Retry
// classification reads the code and Retry-After without matching strings.
type statusError struct {
	code       int
	status     string
	retryAfter string
}

func (e *statusError) Error() string {
	if e.status != "" {
		return "unexpected status " + e.status
	}

	return "unexpected status code " + strconv.Itoa(e.code)
}

// transientError marks a failure worth retrying: a transport error or a body
// read error rather than a permanent status, content type or sentinel.
type transientError struct {
	err error
}

func (e *transientError) Error() string {
	return e.err.Error()
}

func (e *transientError) Unwrap() error {
	return e.err
}

// fetch performs one GET without retrying. It reads only an HTML page under the
// configured size limit, decodes it to UTF-8, and closes the response body on
// every path.
func (c *Client) fetch(ctx context.Context, pageURL string) (page, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return page{}, eris.Wrapf(domain.ErrInvalidURL, "build article request for %s", displayURL(pageURL))
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", acceptHeader)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if eris.Is(err, errTooManyRedirects) || errors.Is(err, context.Canceled) {
			return page{}, eris.Wrapf(err, "fetch article page %s", displayURL(pageURL))
		}

		return page{}, eris.Wrapf(&transientError{err: err}, "fetch article page %s", displayURL(pageURL))
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return page{}, eris.Wrapf(&statusError{
			code:       resp.StatusCode,
			status:     resp.Status,
			retryAfter: resp.Header.Get("Retry-After"),
		}, "fetch article page %s", displayURL(pageURL))
	}

	mediaType, err := parseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return page{}, eris.Wrapf(domain.ErrUnsupportedContent, "fetch article page %s: %v", displayURL(pageURL), err)
	}
	if !isHTMLMediaType(mediaType) {
		return page{}, eris.Wrapf(domain.ErrUnsupportedContent, "fetch article page %s: content type %q", displayURL(pageURL), mediaType)
	}

	raw, err := readBody(resp.Body, c.maxBodyBytes)
	if err != nil {
		if eris.Is(err, domain.ErrResponseTooLarge) {
			return page{}, eris.Wrapf(err, "read article page %s", displayURL(pageURL))
		}

		return page{}, eris.Wrapf(&transientError{err: err}, "read article page %s", displayURL(pageURL))
	}
	body, err := decodeUTF8(raw, resp.Header.Get("Content-Type"))
	if err != nil {
		return page{}, eris.Wrapf(err, "decode article page %s", displayURL(pageURL))
	}

	finalURL := pageURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}

	return page{body: body, finalURL: finalURL, mediaType: mediaType}, nil
}

// parseMediaType returns the media type without parameters. An empty header is
// kept empty so the page is still parsed as HTML.
func parseMediaType(contentType string) (string, error) {
	if strings.TrimSpace(contentType) == "" {
		return "", nil
	}

	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", eris.Wrapf(err, "parse content type %q", contentType)
	}

	return mediaType, nil
}

// isHTMLMediaType accepts the two ways a page declares HTML. A missing header
// is accepted because some servers omit it, and the parser can still decide.
func isHTMLMediaType(mediaType string) bool {
	switch mediaType {
	case "", "text/html", "application/xhtml+xml":
		return true
	default:
		return false
	}
}

// readBody reads at most maxBytes+1 bytes, so an oversized page is detected
// without reading it all into memory or parsing a truncated document.
func readBody(body io.Reader, maxBytes int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, domain.ErrResponseTooLarge
	}

	return data, nil
}

// decodeUTF8 turns the response into UTF-8 using the declared charset, or the
// meta charset/BOM when the header has none. The parser must never see the
// original encoding.
func decodeUTF8(data []byte, contentType string) ([]byte, error) {
	reader, err := charset.NewReader(bytes.NewReader(data), contentType)
	if err != nil {
		return nil, err
	}

	return io.ReadAll(reader)
}

// parsePageURL accepts only an absolute http or https URL with a host. It is
// shared by the robots check and Extract so both reject the same inputs.
func parsePageURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, eris.Wrapf(domain.ErrInvalidURL, "parse article url %s", displayURL(raw))
	}

	scheme := strings.ToLower(parsed.Scheme)
	if parsed.Host == "" || (scheme != "http" && scheme != "https") {
		return nil, eris.Wrapf(domain.ErrInvalidURL, "parse article url %s", displayURL(raw))
	}

	return parsed, nil
}

// displayURL removes any userinfo before a URL is written to an error, so a
// password can never end up in a log line.
func displayURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "article url"
	}
	parsed.User = nil

	return parsed.String()
}
