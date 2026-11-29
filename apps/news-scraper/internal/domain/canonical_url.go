package domain

import (
	"net"
	"net/url"
	"slices"
	"sort"
	"strings"

	"github.com/rotisserie/eris"
)

const (
	schemeHTTP  = "http"
	schemeHTTPS = "https"

	defaultHTTPPort  = "80"
	defaultHTTPSPort = "443"
)

// trackingParams are query parameters that describe how a link was shared
// rather than which article it points at. Any parameter with the utm_ prefix is
// treated the same way, so a new campaign does not need an entry here.
var trackingParams = []string{
	"fbclid",
	"gclid",
	"igshid",
	"mc_cid",
	"mc_eid",
	"yclid",
}

// CanonicalURL returns the normalized form of an article or feed URL. Feeds
// link the same article with different fragments, tracking parameters and
// parameter order, so the normalized form is what deduplication compares; the
// rules have to be stable and cheap to explain.
//
// The scheme and host are lowercased because they are case-insensitive.
// Userinfo, the fragment, a default port, an empty query and a trailing slash
// are dropped, and the remaining query parameters are sorted by name and value.
// The path keeps its case because paths are case-sensitive, and parameters such
// as id=123 are kept because they can select the article.
//
// Only absolute http and https URLs are accepted. Anything else, including a
// relative link, is reported as an error matching ErrInvalidURL.
func CanonicalURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", eris.Wrap(ErrInvalidURL, "empty url")
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		return "", eris.Wrap(ErrInvalidURL, "unparseable url")
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != schemeHTTP && scheme != schemeHTTPS {
		return "", eris.Wrapf(ErrInvalidURL, "scheme %q is not http or https", parsed.Scheme)
	}

	host := canonicalHost(parsed, scheme)
	if host == "" {
		return "", eris.Wrap(ErrInvalidURL, "url has no host")
	}

	canonical := scheme + "://" + host + canonicalPath(parsed.EscapedPath())
	if query := canonicalQuery(parsed.Query()); query != "" {
		canonical += "?" + query
	}

	return canonical, nil
}

// canonicalHost lowercases the host, drops a port that the scheme implies and
// keeps any other port. Userinfo is never copied into the result.
func canonicalHost(parsed *url.URL, scheme string) string {
	host := strings.ToLower(parsed.Hostname())
	if host == "" {
		return ""
	}

	port := parsed.Port()
	if port == "" || isDefaultPort(scheme, port) {
		if strings.Contains(host, ":") {
			return "[" + host + "]"
		}
		return host
	}

	return net.JoinHostPort(host, port)
}

func isDefaultPort(scheme, port string) bool {
	return (scheme == schemeHTTP && port == defaultHTTPPort) ||
		(scheme == schemeHTTPS && port == defaultHTTPSPort)
}

// canonicalPath keeps the root path and removes the trailing slashes of every
// other path.
func canonicalPath(path string) string {
	if trimmed := strings.TrimRight(path, "/"); trimmed != "" {
		return trimmed
	}

	return "/"
}

// canonicalQuery removes tracking parameters, sorts the rest by name and value
// and returns an empty string when no parameter is left.
func canonicalQuery(values url.Values) string {
	for name := range values {
		if isTrackingParam(name) {
			delete(values, name)
		}
	}
	if len(values) == 0 {
		return ""
	}

	for name, list := range values {
		sort.Strings(list)
		values[name] = list
	}

	return values.Encode()
}

func isTrackingParam(name string) bool {
	if strings.HasPrefix(name, "utm_") {
		return true
	}

	return slices.Contains(trackingParams, name)
}
