package extract

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rotisserie/eris"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}

	return data
}

func TestParseFixtureRemovesBoilerplate(t *testing.T) {
	t.Parallel()

	text, err := Parse("https://article.example/full", readFixture(t, "article_full.html"), "")
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}

	paragraphs := []string{
		"Paragraf pertama",
		"Paragraf kedua",
		"Paragraf ketiga",
		"Paragraf keempat",
	}
	last := -1
	for _, paragraph := range paragraphs {
		index := strings.Index(text, paragraph)
		if index < 0 {
			t.Fatalf("text is missing %q:\n%s", paragraph, text)
		}
		if index < last {
			t.Fatalf("%q is out of order:\n%s", paragraph, text)
		}
		last = index
	}

	for _, unwanted := range []string{"Iklan", "Sidebar", "Footer", "Beranda", "script-tidak-boleh-muncul"} {
		if strings.Contains(text, unwanted) {
			t.Fatalf("text contains boilerplate %q:\n%s", unwanted, text)
		}
	}

	if !strings.Contains(text, "&") || !strings.Contains(text, "<tag>") {
		t.Fatalf("entities were not decoded:\n%s", text)
	}
	if !strings.Contains(text, "berita.\nBaris baru") {
		t.Fatalf("the <br> did not produce a line break:\n%s", text)
	}
	if !strings.Contains(text, "Poin pertama") || !strings.Contains(text, "Poin kedua") {
		t.Fatalf("the list was not kept:\n%s", text)
	}
}

func TestParseMinimalFixture(t *testing.T) {
	t.Parallel()

	text, err := Parse("https://article.example/minimal", readFixture(t, "article_minimal.html"), "")
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if !strings.Contains(text, "Artikel pendek namun lengkap") {
		t.Fatalf("text is missing the paragraph:\n%s", text)
	}
}

func TestParseEmptyFixture(t *testing.T) {
	t.Parallel()

	_, err := Parse("https://article.example/empty", readFixture(t, "article_empty.html"), "")
	if err == nil {
		t.Fatal("Parse() returned nil error for a page with no article")
	}
	if !eris.Is(err, domain.ErrNoContent) {
		t.Fatalf("error = %q, want domain.ErrNoContent", err)
	}
}

func TestParseSelector(t *testing.T) {
	t.Parallel()

	body := []byte(`<html><body><div class="body"><p>Satu</p><p>Dua</p></div><aside>Aside</aside></body></html>`)

	text, err := Parse("https://article.example/selector", body, ".body")
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if text != "Satu\n\nDua" {
		t.Fatalf("text = %q, want the matched element only", text)
	}
	if strings.Contains(text, "Aside") {
		t.Fatalf("text contains an unmatched element: %q", text)
	}
}

func TestParseSelectorNoMatch(t *testing.T) {
	t.Parallel()

	body := []byte(`<html><body><p>Satu</p></body></html>`)

	_, err := Parse("https://article.example/selector", body, ".missing")
	if err == nil {
		t.Fatal("Parse() returned nil error for a selector with no match")
	}
	if !eris.Is(err, domain.ErrNoContent) {
		t.Fatalf("error = %q, want domain.ErrNoContent", err)
	}
}

func TestParseInvalidSelectorNamesIt(t *testing.T) {
	t.Parallel()

	body := []byte(`<html><body><p>Satu</p></body></html>`)

	_, err := Parse("https://article.example/selector", body, "div[")
	if err == nil {
		t.Fatal("Parse() returned nil error for an invalid selector")
	}
	if !strings.Contains(err.Error(), "div[") {
		t.Fatalf("error = %q, want it to name the selector", err)
	}
	if eris.Is(err, domain.ErrNoContent) {
		t.Fatal("an invalid selector must not be reported as missing content")
	}
}

func TestParseEmptyBody(t *testing.T) {
	t.Parallel()

	for _, body := range [][]byte{nil, []byte(" \n\t ")} {
		_, err := Parse("https://article.example/empty", body, "")
		if err == nil {
			t.Fatal("Parse() returned nil error for an empty body")
		}
		if !eris.Is(err, domain.ErrNoContent) {
			t.Fatalf("error = %q, want domain.ErrNoContent", err)
		}
	}
}

func TestParseMalformedHTMLDoesNotPanic(t *testing.T) {
	t.Parallel()

	text, err := Parse("https://article.example/malformed", []byte(`<html><body><p>Satu<p>Dua`), "")
	if err != nil {
		if !eris.Is(err, domain.ErrNoContent) {
			t.Fatalf("error = %q, want ErrNoContent or text", err)
		}
		return
	}
	if text == "" {
		t.Fatal("Parse() returned empty text without an error")
	}
}

func TestParseWindows1252Fixture(t *testing.T) {
	t.Parallel()

	data := readFixture(t, "article_windows1252.html")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=windows-1252")
		_, _ = w.Write(data)
	}))
	defer server.Close()

	page, err := testClient(t, Options{}).fetch(context.Background(), server.URL)
	if err != nil {
		t.Fatalf("fetch() returned error: %v", err)
	}

	text, err := Parse(page.finalURL, page.body, "")
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if !strings.Contains(text, "Café") || !strings.Contains(text, "déjà vu") {
		t.Fatalf("text was not decoded from Windows-1252:\n%s", text)
	}
}

func TestNormalizeText(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "empty", input: "", want: ""},
		{name: "spaces and tabs", input: "  a \t b  ", want: "a b"},
		{name: "blank lines", input: "a\n\n\n\nb", want: "a\n\nb"},
		{name: "crlf", input: "a\r\nb", want: "a\nb"},
		{name: "non breaking space", input: "a\u00a0b", want: "a b"},
		{name: "trailing spaces per line", input: "a   \nb  ", want: "a\nb"},
		{name: "paragraphs", input: "a\n\nb", want: "a\n\nb"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := normalizeText(tt.input); got != tt.want {
				t.Fatalf("normalizeText(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
