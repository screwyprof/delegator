-- +migrate Up
-- When the scraper first caught up with TzKT, NULL until then. The web API's readiness reads it. It
-- sits in the checkpoint's row because it is true of the same data: resetting one resets both.
ALTER TABLE scraper_checkpoint ADD COLUMN caught_up_at TIMESTAMP WITH TIME ZONE;
