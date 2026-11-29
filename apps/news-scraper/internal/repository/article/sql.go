package article

import (
	"strconv"
	"strings"
	"time"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// insertColumn pairs a column name with the value a bulk insert binds to it.
// One list drives both the statement and its parameters, so a column cannot be
// added to one side only.
type insertColumn struct {
	name  string
	value func(domain.Article) any
}

// insertColumns lists the columns a crawl writes. The id and the timestamps are
// left out so the database generates them.
var insertColumns = []insertColumn{
	{"source_id", func(a domain.Article) any { return a.SourceID }},
	{"guid", func(a domain.Article) any { return a.GUID }},
	{"url", func(a domain.Article) any { return a.URL }},
	{"canonical_url", func(a domain.Article) any { return a.CanonicalURL }},
	{"title", func(a domain.Article) any { return a.Title }},
	{"author", func(a domain.Article) any { return a.Author }},
	{"language", func(a domain.Article) any { return a.Language }},
	{"summary", func(a domain.Article) any { return a.Summary }},
	{"content", func(a domain.Article) any { return a.Content }},
	{"published_at", func(a domain.Article) any { return utcOrNil(a.PublishedAt) }},
	{"category", func(a domain.Article) any { return stringOrNil(a.Category) }},
	{"categorized_at", func(a domain.Article) any { return utcOrNil(a.CategorizedAt) }},
}

// insertColumnNames is the target column list of the bulk insert, derived from
// insertColumns so the two can never disagree.
var insertColumnNames = columnNames(insertColumns)

// columnNames joins the names of columns in order.
func columnNames(columns []insertColumn) string {
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.name
	}

	return strings.Join(names, ", ")
}

// insertStatement builds one multi-row INSERT with every value bound as a
// parameter. A conflict on the deduplication key is skipped, not updated: a
// crawl must never overwrite a stored article.
func insertStatement(articles []domain.Article) (string, []any) {
	var placeholders strings.Builder
	placeholders.Grow(len(articles) * len(insertColumns) * 4)

	args := make([]any, 0, len(articles)*len(insertColumns))

	for row, item := range articles {
		if row > 0 {
			placeholders.WriteString(", ")
		}

		placeholders.WriteByte('(')
		for column, spec := range insertColumns {
			if column > 0 {
				placeholders.WriteString(", ")
			}

			args = append(args, spec.value(item))
			placeholders.WriteByte('$')
			placeholders.WriteString(strconv.Itoa(len(args)))
		}
		placeholders.WriteByte(')')
	}

	query := "INSERT INTO articles (" + insertColumnNames + ") VALUES " + placeholders.String() +
		" ON CONFLICT (source_id, canonical_url) DO NOTHING"

	return query, args
}

// utcOrNil converts a timestamp to UTC and keeps a missing value as SQL NULL.
func utcOrNil(value *time.Time) any {
	if value == nil {
		return nil
	}

	return value.UTC()
}

// stringOrNil keeps a missing value as SQL NULL.
func stringOrNil(value *string) any {
	if value == nil {
		return nil
	}

	return *value
}
