-- Fiber per 100 g. NULL means that nobody knows it, which is not the same as none. With the source 'estimate' and NULL, not even Gemini could tell.
ALTER TABLE fridge_products ADD COLUMN fiber_100g REAL;
ALTER TABLE fridge_products ADD COLUMN fiber_source TEXT CHECK (fiber_source IN ('manual', 'off', 'label', 'estimate'));

-- The fiber that is known, how much of that is only an estimate, and the calories of the food without a value. What was eaten so far has none.
ALTER TABLE session_ingredients ADD COLUMN fiber REAL NOT NULL DEFAULT 0;
ALTER TABLE session_ingredients ADD COLUMN fiber_estimated REAL NOT NULL DEFAULT 0;
ALTER TABLE session_ingredients ADD COLUMN fiber_unknown_kcal REAL NOT NULL DEFAULT 0;
UPDATE session_ingredients SET fiber_unknown_kcal = kcal;
ALTER TABLE dish_parts ADD COLUMN fiber REAL NOT NULL DEFAULT 0;
ALTER TABLE dish_parts ADD COLUMN fiber_estimated REAL NOT NULL DEFAULT 0;
ALTER TABLE dish_parts ADD COLUMN fiber_unknown_kcal REAL NOT NULL DEFAULT 0;
UPDATE dish_parts SET fiber_unknown_kcal = kcal;
ALTER TABLE macro_logs ADD COLUMN fiber REAL NOT NULL DEFAULT 0;
ALTER TABLE macro_logs ADD COLUMN fiber_estimated REAL NOT NULL DEFAULT 0;
ALTER TABLE macro_logs ADD COLUMN fiber_unknown_kcal REAL NOT NULL DEFAULT 0;
UPDATE macro_logs SET fiber_unknown_kcal = kcal;
