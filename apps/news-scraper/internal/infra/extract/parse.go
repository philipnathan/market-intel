package extract

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"

	"codeberg.org/readeck/go-readability/v2"
	"codeberg.org/readeck/go-readability/v2/render"
	"github.com/andybalholm/cascadia"
	"github.com/rotisserie/eris"
	"golang.org/x/net/html"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

var (
	// spacesPattern collapses runs of horizontal whitespace inside a line while
	// keeping the line structure and any leading indentation.
	spacesPattern = regexp.MustCompile(`[ \t]+`)
	// blankLinesPattern turns any run of three or more newlines into one blank
	// line, so paragraphs are separated but the text does not grow gaps.
	blankLinesPattern = regexp.MustCompile(`\n{3,}`)
)

// Parse turns an HTML page into normalized plain text. With an empty selector
// it runs readability extraction; a non-empty selector is a CSS selector whose
// matched elements supply the text. It performs no I/O, and a page with no
// visible text returns domain.ErrNoContent.
func Parse(pageURL string, body []byte, selector string) (string, error) {
	if len(bytes.TrimSpace(body)) == 0 {
		return "", eris.Wrapf(domain.ErrNoContent, "extract %s: empty body", displayURL(pageURL))
	}

	if strings.TrimSpace(selector) == "" {
		return parseReadable(pageURL, body)
	}

	return parseSelector(pageURL, body, selector)
}

// parseReadable lets readability find the main article content and renders it
// as plain text.
func parseReadable(pageURL string, body []byte) (string, error) {
	parsedURL, err := url.Parse(pageURL)
	if err != nil {
		return "", eris.Wrapf(domain.ErrInvalidURL, "parse article url %s", displayURL(pageURL))
	}

	article, err := readability.FromReader(bytes.NewReader(body), parsedURL)
	if err != nil {
		return "", eris.Wrapf(err, "extract readable content from %s", displayURL(pageURL))
	}
	if article.Node == nil {
		return "", eris.Wrapf(domain.ErrNoContent, "extract %s: no readable content", displayURL(pageURL))
	}

	var text strings.Builder
	if err := article.RenderText(&text); err != nil {
		return "", eris.Wrapf(domain.ErrNoContent, "extract %s: %v", displayURL(pageURL), err)
	}

	normalized := normalizeText(text.String())
	if normalized == "" {
		return "", eris.Wrapf(domain.ErrNoContent, "extract %s: no visible text", displayURL(pageURL))
	}

	return normalized, nil
}

// parseSelector applies a CSS selector to the document and joins the text of
// every matched element. It is the per-source escape hatch for pages where
// readability picks the wrong container.
func parseSelector(pageURL string, body []byte, selector string) (string, error) {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", eris.Wrapf(err, "parse html from %s", displayURL(pageURL))
	}

	parsedSelector, err := cascadia.Parse(selector)
	if err != nil {
		return "", eris.Wrapf(err, "parse selector %q", selector)
	}

	matches := cascadia.QueryAll(doc, parsedSelector)
	parts := make([]string, 0, len(matches))
	for _, match := range matches {
		text := normalizeText(render.InnerText(match))
		if text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return "", eris.Wrapf(domain.ErrNoContent, "extract %s: selector %q matched no text", displayURL(pageURL), selector)
	}

	return strings.Join(parts, "\n\n"), nil
}

// normalizeText makes the output stable: LF line endings, no non-breaking
// spaces, collapsed horizontal whitespace, no trailing spaces, at most one
// blank line between paragraphs, and no leading or trailing blank space.
func normalizeText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\u00A0", " ")

	lines := strings.Split(text, "\n")
	for i, line := range lines {
		line = spacesPattern.ReplaceAllString(line, " ")
		lines[i] = strings.TrimRight(line, " ")
	}

	text = strings.Join(lines, "\n")
	text = blankLinesPattern.ReplaceAllString(text, "\n\n")

	return strings.TrimSpace(text)
}
