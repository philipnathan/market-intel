package app

import (
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/infra/database"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/article"
	"github.com/philipnathan/market-intel/apps/news-scraper/internal/repository/source"
)

// Repositories holds the repositories the crawler needs, all on the
// application's one pool.
type Repositories struct {
	Sources  *source.Repository
	Articles *article.Repository
}

// RegisterRepositories builds the repositories. It only assembles; the pool is
// opened and closed by main, and no query runs here.
func RegisterRepositories(db *database.DB) Repositories {
	return Repositories{
		Sources:  source.New(db.GORM),
		Articles: article.New(db.GORM, db.SQL),
	}
}
