-- Recipes from videos are written in the background. Rows that are still 'queued' continue after a restart.
ALTER TABLE media_drops ADD COLUMN recipe TEXT NOT NULL DEFAULT 'none' CHECK (recipe IN ('none', 'queued', 'failed'));
ALTER TABLE media_drops ADD COLUMN recipe_error TEXT NOT NULL DEFAULT '';
ALTER TABLE media_drops ADD COLUMN recipe_id INTEGER REFERENCES recipes(id) ON DELETE SET NULL;
