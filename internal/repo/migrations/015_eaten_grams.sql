-- How much of a product somebody ate. The fridge may have had less, and then only taken_grams went out of it.
ALTER TABLE macro_logs ADD COLUMN eaten_grams REAL NOT NULL DEFAULT 0;
UPDATE macro_logs SET eaten_grams = taken_grams;
