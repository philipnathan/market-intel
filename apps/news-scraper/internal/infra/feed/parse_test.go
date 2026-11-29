package feed

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mmcdole/gofeed"
)

const atomFeed = `<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Example</title>
  <id>urn:example</id>
  <updated>2026-10-20T07:28:00Z</updated>
  <entry>
    <title>Judul artikel</title>
    <link href="https://example.test/berita/1/?utm_source=feed#top"/>
    <id>urn:example:1</id>
    <author><name>Penulis Satu</name></author>
    <summary>Ringkasan</summary>
    <content type="html">&lt;p&gt;Halo &lt;b&gt;dunia&lt;/b&gt;&lt;/p&gt;</content>
    <published>2026-10-20T14:28:00+07:00</published>
  </entry>
</feed>`

func TestParseMapsAtomEntry(t *testing.T) {
	t.Parallel()

	items, err := Parse("https://example.test/feed.atom", []byte(atomFeed))
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("parsed %d items, want 1", len(items))
	}

	got := items[0]
	if got.GUID != "urn:example:1" {
		t.Fatalf("GUID = %q, want %q", got.GUID, "urn:example:1")
	}
	if got.URL != "https://example.test/berita/1/?utm_source=feed#top" {
		t.Fatalf("URL = %q, want the link as published", got.URL)
	}
	if got.CanonicalURL != "https://example.test/berita/1" {
		t.Fatalf("CanonicalURL = %q, want the normalized link", got.CanonicalURL)
	}
	if got.Title != "Judul artikel" {
		t.Fatalf("Title = %q, want %q", got.Title, "Judul artikel")
	}
	if got.Author != "Penulis Satu" {
		t.Fatalf("Author = %q, want %q", got.Author, "Penulis Satu")
	}
	if got.Summary != "Ringkasan" {
		t.Fatalf("Summary = %q, want %q", got.Summary, "Ringkasan")
	}
	if got.Content != "<p>Halo <b>dunia</b></p>" {
		t.Fatalf("Content = %q, want the HTML preserved", got.Content)
	}

	wantTime := time.Date(2026, 10, 20, 7, 28, 0, 0, time.UTC)
	if got.PublishedAt == nil {
		t.Fatal("PublishedAt = nil, want a time")
	}
	if !got.PublishedAt.Equal(wantTime) {
		t.Fatalf("PublishedAt = %s, want %s", got.PublishedAt, wantTime)
	}
	if got.PublishedAt.Location() != time.UTC {
		t.Fatalf("PublishedAt location = %s, want UTC", got.PublishedAt.Location())
	}
}

func TestParseMapsRSSItem(t *testing.T) {
	t.Parallel()

	document := `<?xml version="1.0"?>
<rss version="2.0" xmlns:content="http://purl.org/rss/1.0/modules/content/" xmlns:dc="http://purl.org/dc/elements/1.1/">
  <channel>
    <title>Example</title>
    <link>https://example.test/</link>
    <description>Example feed</description>
    <item>
      <title>Berita</title>
      <link>https://example.test/berita/2/</link>
      <guid>guid-2</guid>
      <dc:creator>Editor</dc:creator>
      <description>Ringkasan RSS</description>
      <content:encoded><![CDATA[<p>Isi penuh</p>]]></content:encoded>
      <pubDate>Tue, 20 Oct 2026 14:28:00 +0700</pubDate>
    </item>
  </channel>
</rss>`

	items, err := Parse("https://example.test/feed.xml", []byte(document))
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("parsed %d items, want 1", len(items))
	}

	got := items[0]
	if got.GUID != "guid-2" || got.Title != "Berita" {
		t.Fatalf("item = %+v, want guid-2 and Berita", got)
	}
	if got.URL != "https://example.test/berita/2/" {
		t.Fatalf("URL = %q, want the link as published", got.URL)
	}
	if got.CanonicalURL != "https://example.test/berita/2" {
		t.Fatalf("CanonicalURL = %q, want the trailing slash removed", got.CanonicalURL)
	}
	if got.Author != "Editor" {
		t.Fatalf("Author = %q, want the dc:creator value", got.Author)
	}
	if got.Summary != "Ringkasan RSS" || got.Content != "<p>Isi penuh</p>" {
		t.Fatalf("summary/content = %q / %q, want the RSS description and content:encoded", got.Summary, got.Content)
	}
	if got.PublishedAt == nil || !got.PublishedAt.Equal(time.Date(2026, 10, 20, 7, 28, 0, 0, time.UTC)) {
		t.Fatalf("PublishedAt = %v, want 2026-10-20 07:28 UTC", got.PublishedAt)
	}
}

func TestParseDateFallback(t *testing.T) {
	t.Parallel()

	document := func(entryBody string) []byte {
		return []byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <title>Example</title>
  <id>urn:example</id>
  <updated>2026-10-20T00:00:00Z</updated>
  <entry>
    <title>Judul</title>
    <link href="https://example.test/a"/>
    <id>urn:example:a</id>
    <author><name>Penulis</name></author>
` + entryBody + `
  </entry>
</feed>`)
	}

	tests := []struct {
		name     string
		dates    string
		wantTime *time.Time
	}{
		{
			name:     "published wins over updated",
			dates:    "<published>2026-10-20T14:28:00+07:00</published><updated>2026-10-25T00:00:00Z</updated>",
			wantTime: newTime(2026, 10, 20, 7, 28),
		},
		{
			name:     "updated is the fallback",
			dates:    "<updated>2026-10-21T07:28:00Z</updated>",
			wantTime: newTime(2026, 10, 21, 7, 28),
		},
		{
			name:     "no date stays nil",
			dates:    "",
			wantTime: nil,
		},
		{
			name:     "a negative offset is converted to UTC",
			dates:    "<published>2026-10-20T02:28:00-05:00</published>",
			wantTime: newTime(2026, 10, 20, 7, 28),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items, err := Parse("https://example.test/feed.atom", document(tt.dates))
			if err != nil {
				t.Fatalf("Parse() returned error: %v", err)
			}
			if len(items) != 1 {
				t.Fatalf("parsed %d items, want 1", len(items))
			}

			got := items[0].PublishedAt
			if tt.wantTime == nil {
				if got != nil {
					t.Fatalf("PublishedAt = %v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatalf("PublishedAt = nil, want %v", tt.wantTime)
			}
			if !got.Equal(*tt.wantTime) || got.Location() != time.UTC {
				t.Fatalf("PublishedAt = %v, want %v in UTC", got, tt.wantTime)
			}
		})
	}
}

func TestParseRSSDateFormats(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		pubDate string
	}{
		{name: "numeric offset", pubDate: "Tue, 20 Oct 2026 14:28:00 +0700"},
		{name: "GMT", pubDate: "Tue, 20 Oct 2026 07:28:00 GMT"},
		{name: "negative offset", pubDate: "Tue, 20 Oct 2026 02:28:00 -0500"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			document := `<?xml version="1.0"?>
<rss version="2.0"><channel><title>Example</title>
<item><title>Berita</title><link>https://example.test/a</link><pubDate>` + tt.pubDate + `</pubDate></item>
</channel></rss>`

			items, err := Parse("https://example.test/feed.xml", []byte(document))
			if err != nil {
				t.Fatalf("Parse() returned error: %v", err)
			}
			if len(items) != 1 || items[0].PublishedAt == nil {
				t.Fatalf("items = %+v, want one item with a date", items)
			}
			if !items[0].PublishedAt.Equal(time.Date(2026, 10, 20, 7, 28, 0, 0, time.UTC)) {
				t.Fatalf("PublishedAt = %v, want 2026-10-20 07:28 UTC", items[0].PublishedAt)
			}
		})
	}
}

func TestParseKeepsItemsWithAnInvalidLinkExceptWithoutLink(t *testing.T) {
	t.Parallel()

	document := `<?xml version="1.0"?>
<rss version="2.0"><channel><title>Example</title>
<item><title>Broken</title><link>not-a-url</link></item>
<item><title>No link</title></item>
<item><title>Fine</title><link>https://example.test/c</link></item>
</channel></rss>`

	items, err := Parse("https://example.test/feed.xml", []byte(document))
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("parsed %d items, want 2: %+v", len(items), items)
	}
	if items[0].Title != "Broken" || items[0].CanonicalURL != "" {
		t.Fatalf("first item = %+v, want it kept with an empty canonical URL", items[0])
	}
	if items[1].Title != "Fine" || items[1].CanonicalURL != "https://example.test/c" {
		t.Fatalf("second item = %+v, want the valid item", items[1])
	}
}

func TestParseErrorNamesTheFeedButHidesCredentials(t *testing.T) {
	t.Parallel()

	_, err := Parse("https://user:secret@example.test/feed", []byte("not a feed"))
	if err == nil {
		t.Fatal("Parse() returned no error for a non-feed document")
	}
	if !strings.Contains(err.Error(), "parse feed https://example.test/feed") {
		t.Fatalf("error = %q, want it to name the feed URL", err)
	}
	if strings.Contains(err.Error(), "secret") {
		t.Fatalf("error leaks the password: %v", err)
	}
}

func TestItemAuthorFallsBackToTheLegacyField(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		item *gofeed.Item
		want string
	}{
		{
			name: "first named author",
			item: &gofeed.Item{Authors: []*gofeed.Person{{Name: "A"}, {Name: "B"}}},
			want: "A",
		},
		{
			name: "skips an author without a name",
			item: &gofeed.Item{Authors: []*gofeed.Person{{Name: ""}, {Name: "B"}}},
			want: "B",
		},
		{
			name: "legacy author",
			item: &gofeed.Item{Author: &gofeed.Person{Name: "Legacy"}},
			want: "Legacy",
		},
		{
			name: "no author",
			item: &gofeed.Item{},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := itemAuthor(tt.item); got != tt.want {
				t.Fatalf("itemAuthor() = %q, want %q", got, tt.want)
			}
		})
	}
}

func newTime(year int, month time.Month, day, hour, minute int) *time.Time {
	value := time.Date(year, month, day, hour, minute, 0, 0, time.UTC)
	return &value
}

func TestParseFixtures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		file          string
		wantItems     int
		wantTitle     string
		wantLink      string
		wantCanonical string
		wantAuthor    string
		wantSummary   string
		wantContent   string
		wantPublished *time.Time
	}{
		{
			name:          "antara rss",
			file:          "antara_rss.xml",
			wantItems:     2,
			wantTitle:     "Contoh berita terkini",
			wantLink:      "https://www.antaranews.com/berita/1001/contoh-berita-terkini/?utm_source=rss&utm_medium=feed#komentar",
			wantCanonical: "https://www.antaranews.com/berita/1001/contoh-berita-terkini",
			wantAuthor:    "Redaksi Contoh",
			wantSummary:   "Ringkasan contoh berita pertama.",
			wantContent:   "<p>Isi penuh contoh berita pertama.</p>",
			wantPublished: newTime(2026, 10, 20, 7, 28),
		},
		{
			name:          "global voices rss",
			file:          "global_voices_rss.xml",
			wantItems:     1,
			wantTitle:     "Sample community story",
			wantLink:      "https://globalvoices.example/2026/10/20/sample-community-story/",
			wantCanonical: "https://globalvoices.example/2026/10/20/sample-community-story",
			wantAuthor:    "Sample Author",
			wantSummary:   "Sample summary for the community story.",
			wantContent:   "<p>Sample body text.</p>",
			wantPublished: newTime(2026, 10, 20, 7, 28),
		},
		{
			name:          "the conversation atom",
			file:          "the_conversation_atom.xml",
			wantItems:     1,
			wantTitle:     "Sample analysis piece",
			wantLink:      "https://theconversation.example/sample-analysis-piece-3003",
			wantCanonical: "https://theconversation.example/sample-analysis-piece-3003",
			wantAuthor:    "Sample Scholar",
			wantSummary:   "Sample summary of the analysis.",
			wantContent:   "<p>Sample body with <strong>markup</strong>.</p>",
			wantPublished: newTime(2026, 10, 20, 7, 28),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(filepath.Join("testdata", tt.file))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}

			items, err := Parse("https://example.test/feed", data)
			if err != nil {
				t.Fatalf("Parse() returned error: %v", err)
			}
			if len(items) != tt.wantItems {
				t.Fatalf("parsed %d items, want %d", len(items), tt.wantItems)
			}

			first := items[0]
			if first.Title != tt.wantTitle || first.URL != tt.wantLink {
				t.Fatalf("title/link = %q / %q, want %q / %q", first.Title, first.URL, tt.wantTitle, tt.wantLink)
			}
			if first.CanonicalURL != tt.wantCanonical {
				t.Fatalf("CanonicalURL = %q, want %q", first.CanonicalURL, tt.wantCanonical)
			}
			if first.Author != tt.wantAuthor || first.Summary != tt.wantSummary {
				t.Fatalf("author/summary = %q / %q, want %q / %q", first.Author, first.Summary, tt.wantAuthor, tt.wantSummary)
			}
			if first.Content != tt.wantContent {
				t.Fatalf("Content = %q, want %q", first.Content, tt.wantContent)
			}
			if tt.wantPublished == nil {
				if first.PublishedAt != nil {
					t.Fatalf("PublishedAt = %v, want nil", first.PublishedAt)
				}
				return
			}
			if first.PublishedAt == nil || !first.PublishedAt.Equal(*tt.wantPublished) || first.PublishedAt.Location() != time.UTC {
				t.Fatalf("PublishedAt = %v, want %v in UTC", first.PublishedAt, tt.wantPublished)
			}
		})
	}
}

func TestParseEdgeCaseFixture(t *testing.T) {
	t.Parallel()

	data, err := os.ReadFile(filepath.Join("testdata", "edge_cases.xml"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	items, err := Parse("https://example.test/feed", data)
	if err != nil {
		t.Fatalf("Parse() returned error: %v", err)
	}
	if len(items) != 4 {
		t.Fatalf("parsed %d items, want 4: %+v", len(items), items)
	}

	if items[0].Title != "No date" || items[0].PublishedAt != nil {
		t.Fatalf("first item = %+v, want a missing date to stay nil", items[0])
	}
	if items[1].Summary != `Tom & Jerry's "show"` {
		t.Fatalf("summary = %q, want the decoded entities", items[1].Summary)
	}
	if items[2].Title != "Invalid link" || items[2].CanonicalURL != "" {
		t.Fatalf("third item = %+v, want it kept with an empty canonical URL", items[2])
	}
	if items[3].GUID != "guid-5" {
		t.Fatalf("GUID = %q, want guid-5", items[3].GUID)
	}
}
