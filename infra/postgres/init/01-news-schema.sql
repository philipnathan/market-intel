-- Local development provisioning for apps/news-scraper.
-- Runs once, when the PostgreSQL data directory is initialised, and is
-- idempotent so it can also be re-run by hand.
--
-- The password below is a local compose credential, not a secret. Real
-- environments override the database URL instead.
--
-- The app's migrations must not create the role or the schema; provisioning
-- stays in this infrastructure script.

DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'news_scraper') THEN
        CREATE ROLE news_scraper LOGIN PASSWORD 'news_scraper';
    END IF;
END
$$;

-- One schema per app: the app connects as this role and its unqualified
-- objects, including goose's version table, stay inside `news`.
ALTER ROLE news_scraper SET search_path = news, public;

CREATE SCHEMA IF NOT EXISTS news AUTHORIZATION news_scraper;
