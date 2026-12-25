CREATE TABLE household_profiles (
    person          TEXT PRIMARY KEY CHECK (person IN ('me', 'wife')),
    display_name    TEXT NOT NULL,
    kcal_goal       INTEGER NOT NULL DEFAULT 2000,
    protein_goal_g  INTEGER NOT NULL DEFAULT 120,
    fat_goal_g      INTEGER NOT NULL DEFAULT 65,
    carbs_goal_g    INTEGER NOT NULL DEFAULT 220
);

CREATE TABLE fridge_products (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    barcode         TEXT UNIQUE,
    name            TEXT NOT NULL,
    category        TEXT NOT NULL DEFAULT 'pantry',
    stock_status    TEXT NOT NULL DEFAULT 'have' CHECK (stock_status IN ('have', 'low', 'out')),
    default_unit    TEXT NOT NULL DEFAULT 'g' CHECK (default_unit IN ('g', 'ml', 'pcs')),
    grams_per_piece REAL, -- required when default_unit = 'pcs' for macro math
    kcal_100g       REAL NOT NULL DEFAULT 0,
    protein_100g    REAL NOT NULL DEFAULT 0,
    fat_100g        REAL NOT NULL DEFAULT 0,
    carbs_100g      REAL NOT NULL DEFAULT 0,
    source          TEXT NOT NULL DEFAULT 'manual', -- 'off' | 'gemini_vision' | 'manual'
    image_path      TEXT,
    updated_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE recipes (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    title           TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'planned' CHECK (status IN ('planned', 'cooked')),
    is_favorite     INTEGER NOT NULL DEFAULT 0,
    source_url      TEXT,
    source_type     TEXT, -- 'telegram' | 'youtube' | 'instagram' | 'manual'
    image_path      TEXT,
    servings        INTEGER NOT NULL DEFAULT 2,
    est_total_sec   INTEGER NOT NULL DEFAULT 0,
    last_actual_sec INTEGER,
    steps_json      TEXT NOT NULL, -- [{step_num, text, est_timer_sec}]
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE recipe_ingredients (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id       INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    amount          REAL NOT NULL,
    unit            TEXT NOT NULL DEFAULT 'g', -- 'g' | 'ml' | 'pcs' | 'tbsp' | 'tsp'
    store_category  TEXT NOT NULL DEFAULT 'pantry'
);

CREATE INDEX idx_recipe_ingredients_recipe ON recipe_ingredients(recipe_id);

CREATE TABLE shopping_items (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id       INTEGER REFERENCES recipes(id) ON DELETE SET NULL,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    quantity_text   TEXT,
    store_category  TEXT NOT NULL DEFAULT 'pantry',
    is_bought       INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE cooking_sessions (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id       INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'completed', 'abandoned')),
    started_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    finished_at     DATETIME,
    actual_total_sec INTEGER
);

CREATE TABLE session_timers (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id           INTEGER NOT NULL REFERENCES cooking_sessions(id) ON DELETE CASCADE,
    step_num             INTEGER NOT NULL,
    label                TEXT NOT NULL,
    est_sec              INTEGER NOT NULL,
    ends_at              DATETIME, -- UTC timestamp when timer expires (NULL if paused/not started)
    paused_remaining_sec INTEGER,
    actual_sec           INTEGER,  -- final recorded duration (adjustable via -1m/+1m)
    status               TEXT NOT NULL DEFAULT 'idle' CHECK (status IN ('idle', 'running', 'paused', 'done')),
    notified_telegram    INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX idx_session_timers_session ON session_timers(session_id);

CREATE TABLE session_ingredients (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id      INTEGER NOT NULL REFERENCES cooking_sessions(id) ON DELETE CASCADE,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    grams_used      REAL NOT NULL,
    kcal            REAL NOT NULL,
    protein         REAL NOT NULL,
    fat             REAL NOT NULL,
    carbs           REAL NOT NULL
);

CREATE INDEX idx_session_ingredients_session ON session_ingredients(session_id);

CREATE TABLE macro_logs (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    log_date        TEXT NOT NULL, -- 'YYYY-MM-DD' for fast calendar queries
    person          TEXT NOT NULL CHECK (person IN ('me', 'wife')),
    meal_type       TEXT NOT NULL DEFAULT 'dinner' CHECK (meal_type IN ('breakfast', 'lunch', 'dinner', 'snack')),
    entry_name      TEXT NOT NULL,
    session_id      INTEGER REFERENCES cooking_sessions(id) ON DELETE SET NULL,
    product_id      INTEGER REFERENCES fridge_products(id) ON DELETE SET NULL,
    grams_or_portion TEXT, -- e.g. '55% split' or '150g'
    kcal            REAL NOT NULL,
    protein         REAL NOT NULL,
    fat             REAL NOT NULL,
    carbs           REAL NOT NULL,
    logged_at       DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX idx_macro_logs_date_person ON macro_logs(log_date, person);

CREATE TABLE media_drops (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    platform        TEXT NOT NULL CHECK (platform IN ('youtube', 'instagram', 'spotify')),
    url             TEXT NOT NULL,
    title           TEXT,
    caption         TEXT,
    local_video_path TEXT,
    thumbnail_path  TEXT,
    sender          TEXT NOT NULL,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE home_items (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    type            TEXT NOT NULL CHECK (type IN ('calendar', 'task')),
    title           TEXT NOT NULL,
    due_at          DATETIME,
    is_completed    INTEGER NOT NULL DEFAULT 0,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE memory_notes (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    source_type     TEXT NOT NULL DEFAULT 'text', -- 'text' | 'photo'
    content_text    TEXT NOT NULL,
    photo_path      TEXT,
    event_date      TEXT,
    created_at      DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Not in the PRD: the app shows one active cooking pill, so allow one active session.
CREATE UNIQUE INDEX idx_one_active_session ON cooking_sessions(status) WHERE status = 'active';

INSERT INTO household_profiles (person, display_name) VALUES ('me', 'You'), ('wife', 'Wife');
