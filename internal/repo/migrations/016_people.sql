-- "me" and "wife" were true for only one of the two people. Now they are person1 and person2, and their names say who that is.
CREATE TABLE new_profiles (
    person          TEXT PRIMARY KEY CHECK (person IN ('person1', 'person2')),
    display_name    TEXT NOT NULL DEFAULT '', -- empty until somebody enters it
    name_asked      INTEGER NOT NULL DEFAULT 0, -- the bot asks only once
    goal_by         TEXT NOT NULL DEFAULT 'calories' CHECK (goal_by IN ('calories', 'macros')),
    kcal_goal       INTEGER NOT NULL DEFAULT 2000, -- with 'macros', it follows from the grams
    protein_goal_g  INTEGER NOT NULL DEFAULT 0, -- the grams are only set with 'macros'
    fat_goal_g      INTEGER NOT NULL DEFAULT 0,
    carbs_goal_g    INTEGER NOT NULL DEFAULT 0
);
INSERT INTO new_profiles (person, display_name, kcal_goal)
    SELECT CASE person WHEN 'me' THEN 'person1' ELSE 'person2' END, CASE WHEN display_name IN ('You', 'Wife') THEN '' ELSE display_name END, kcal_goal
    FROM household_profiles;
DROP TABLE household_profiles;
ALTER TABLE new_profiles RENAME TO household_profiles;

-- SQLite cannot change the CHECK of a column.
CREATE TABLE new_logs (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    log_date         TEXT NOT NULL, -- 'YYYY-MM-DD' for fast calendar queries
    person           TEXT NOT NULL CHECK (person IN ('person1', 'person2')),
    meal_type        TEXT NOT NULL DEFAULT 'dinner' CHECK (meal_type IN ('breakfast', 'lunch', 'dinner', 'snack')),
    entry_name       TEXT NOT NULL,
    session_id       INTEGER REFERENCES cooking_sessions(id) ON DELETE SET NULL,
    product_id       INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    grams_or_portion TEXT, -- e.g. '55%' or '150 g'
    kcal             REAL NOT NULL,
    protein          REAL NOT NULL,
    fat              REAL NOT NULL,
    carbs            REAL NOT NULL,
    logged_at        DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    source           TEXT NOT NULL DEFAULT 'manual',
    confidence       INTEGER CHECK (confidence BETWEEN 0 AND 100),
    taken_grams      REAL NOT NULL DEFAULT 0,
    eaten_grams      REAL NOT NULL DEFAULT 0
);
INSERT INTO new_logs
    SELECT id, log_date, CASE person WHEN 'me' THEN 'person1' ELSE 'person2' END, meal_type, entry_name, session_id, product_id, grams_or_portion,
        kcal, protein, fat, carbs, logged_at, source, confidence, taken_grams, eaten_grams
    FROM macro_logs;
DROP TABLE macro_logs;
ALTER TABLE new_logs RENAME TO macro_logs;
CREATE INDEX idx_macro_logs_date_person ON macro_logs(log_date, person);
