-- What the household has chosen for the whole app. There is always exactly one row.
CREATE TABLE settings (
    id       INTEGER PRIMARY KEY CHECK (id = 1),
    language TEXT NOT NULL DEFAULT 'en' -- of recipes and goods
);
INSERT INTO settings (id) VALUES (1);
