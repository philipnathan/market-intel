package source_test

import (
	"testing"

	"github.com/rotisserie/eris"
	"gorm.io/gorm"

	"github.com/philipnathan/market-intel/apps/news-scraper/internal/domain"
)

// Every layer wraps database errors with eris. Wrapping must not hide the
// original error, because that is what the repository maps to a domain
// sentinel and what callers compare against.
func TestErisIsFindsWrappedGORMErrors(t *testing.T) {
	wrapped := eris.Wrap(eris.Wrap(gorm.ErrRecordNotFound, "get source by feed url"), "repository")

	if !eris.Is(wrapped, gorm.ErrRecordNotFound) {
		t.Fatal("eris.Is did not find gorm.ErrRecordNotFound after wrapping")
	}
	if eris.Is(wrapped, domain.ErrNotFound) {
		t.Fatal("eris.Is matched domain.ErrNotFound for a bare GORM error")
	}
}
