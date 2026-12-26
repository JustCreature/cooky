-- How much of a product went out of the fridge with a diary entry, so that it can go back when the entry was wrong.
ALTER TABLE macro_logs ADD COLUMN taken_grams REAL NOT NULL DEFAULT 0;
