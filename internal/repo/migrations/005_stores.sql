CREATE TABLE stores (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    name            TEXT NOT NULL COLLATE NOCASE UNIQUE
);

CREATE TABLE store_aisles (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    store_id        INTEGER NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    position        INTEGER NOT NULL, -- walking order
    name            TEXT NOT NULL,
    goods           TEXT NOT NULL DEFAULT '',
    photo_path      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_store_aisles ON store_aisles(store_id, position);

-- Where Gemini expects an item, so that it is asked only once. No aisle means that the store map has no place for it.
CREATE TABLE store_items (
    store_id        INTEGER NOT NULL REFERENCES stores(id) ON DELETE CASCADE,
    item            TEXT NOT NULL,
    aisle_id        INTEGER REFERENCES store_aisles(id) ON DELETE CASCADE,
    PRIMARY KEY (store_id, item)
);
