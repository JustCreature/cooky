-- Reels are downloaded in the background. Rows that are still 'queued' continue after a restart.
ALTER TABLE media_drops ADD COLUMN download TEXT NOT NULL DEFAULT 'none' CHECK (download IN ('none', 'queued', 'failed'));
CREATE UNIQUE INDEX idx_media_drops_url ON media_drops(url) WHERE url <> '';
