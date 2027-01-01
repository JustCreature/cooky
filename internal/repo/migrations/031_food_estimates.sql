-- What food usually has that the fridge does not know, such as the sugar of a recipe. By name, so that every recipe knows it, and nobody asks twice.
CREATE TABLE food_estimates (
    name          TEXT PRIMARY KEY COLLATE NOCASE,
    kcal_100g     REAL NOT NULL,
    protein_100g  REAL NOT NULL,
    fat_100g      REAL NOT NULL,
    carbs_100g    REAL NOT NULL,
    fiber_100g    REAL NOT NULL,
    piece_grams   REAL NOT NULL DEFAULT 0, -- what one usually weighs. 0 when nobody counts this food
    package_grams REAL NOT NULL DEFAULT 0,
    confidence    INTEGER NOT NULL CHECK (confidence BETWEEN 0 AND 100),
    created_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);
ALTER TABLE dish_parts ADD COLUMN is_estimated INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_ingredients ADD COLUMN is_estimated INTEGER NOT NULL DEFAULT 0;
