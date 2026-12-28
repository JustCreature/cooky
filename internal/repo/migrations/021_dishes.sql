-- What was cooked and eaten, as it was. Its recipe can change or go, and the diary still knows.
CREATE TABLE dishes (
    id        INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id INTEGER REFERENCES recipes(id) ON DELETE SET NULL,
    cooked_on TEXT NOT NULL -- 'YYYY-MM-DD'
);
CREATE TABLE dish_parts (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    dish_id     INTEGER NOT NULL REFERENCES dishes(id) ON DELETE CASCADE,
    product_id  INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name        TEXT NOT NULL,
    grams       REAL NOT NULL, -- in the whole dish
    taken_grams REAL NOT NULL DEFAULT 0, -- how many of them the fridge had
    kcal        REAL NOT NULL, -- of all these grams, like the next three
    protein     REAL NOT NULL,
    fat         REAL NOT NULL,
    carbs       REAL NOT NULL,
    source      TEXT NOT NULL,
    confidence  INTEGER CHECK (confidence BETWEEN 0 AND 100)
);
CREATE INDEX idx_dish_parts_dish ON dish_parts(dish_id);

ALTER TABLE macro_logs ADD COLUMN dish_id INTEGER REFERENCES dishes(id) ON DELETE SET NULL;
ALTER TABLE macro_logs ADD COLUMN portion REAL NOT NULL DEFAULT 0; -- of the dish, such as 0.65

-- Only where somebody ate more or less of something than their portion has, such as no sauce.
CREATE TABLE eaten_parts (
    log_id  INTEGER NOT NULL REFERENCES macro_logs(id) ON DELETE CASCADE,
    part_id INTEGER NOT NULL REFERENCES dish_parts(id) ON DELETE CASCADE,
    grams   REAL NOT NULL,
    PRIMARY KEY (log_id, part_id)
);

-- The dishes so far. Nobody knows how much of them the fridge had, so correcting them does not change it.
INSERT INTO dishes (id, recipe_id, cooked_on)
    SELECT s.id, s.recipe_id, min(l.log_date) FROM macro_logs l JOIN cooking_sessions s ON s.id = l.session_id
    WHERE l.grams_or_portion LIKE '%|%' ESCAPE '|' GROUP BY s.id;
INSERT INTO dish_parts (dish_id, product_id, name, grams, kcal, protein, fat, carbs, source, confidence)
    SELECT session_id, product_id, name, grams_used, kcal, protein, fat, carbs, source, confidence
    FROM session_ingredients WHERE session_id IN (SELECT id FROM dishes) AND grams_used > 0 ORDER BY id;
UPDATE macro_logs SET dish_id = session_id, portion = CAST(grams_or_portion AS REAL) / 100
    WHERE session_id IN (SELECT id FROM dishes) AND grams_or_portion LIKE '%|%' ESCAPE '|'
    -- Values that somebody has typed since then stay as they are.
    AND abs(kcal - CAST(grams_or_portion AS REAL) / 100 * (SELECT sum(p.kcal) FROM dish_parts p WHERE p.dish_id = session_id)) < 1;
