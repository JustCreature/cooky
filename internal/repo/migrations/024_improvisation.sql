-- People cook without a recipe and say what they do: an improvisation. Its name and ingredients are a draft among the recipes, so they change like
-- those of any recipe. It is never over: without cooking_since it is paused, and somebody can go on with it.
ALTER TABLE recipes ADD COLUMN is_draft INTEGER NOT NULL DEFAULT 0;

CREATE TABLE improvisations (
    recipe_id     INTEGER PRIMARY KEY REFERENCES recipes(id) ON DELETE CASCADE,
    cooking_since DATETIME, -- one of them at most is on the stove
    spent_sec     INTEGER NOT NULL DEFAULT 0, -- before that
    is_named      INTEGER NOT NULL DEFAULT 0, -- by people, so the app leaves the name alone
    writing       TEXT NOT NULL DEFAULT '' CHECK (writing IN ('', 'queued', 'failed')),
    written_id    INTEGER REFERENCES recipes(id) ON DELETE SET NULL, -- the recipe that was written of it
    dish_id       INTEGER REFERENCES dishes(id) ON DELETE SET NULL, -- since it was finished or paused for the first time. The fridge and the diary follow it
    created_at    DATETIME NOT NULL
);
CREATE UNIQUE INDEX idx_one_improvisation_on_the_stove ON improvisations((1)) WHERE cooking_since IS NOT NULL;
CREATE INDEX idx_improvisations_dish ON improvisations(dish_id);

CREATE TABLE cooking_notes (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    improvisation_id INTEGER NOT NULL REFERENCES improvisations(recipe_id) ON DELETE CASCADE,
    kind             TEXT NOT NULL CHECK (kind IN ('said', 'timer')),
    text             TEXT NOT NULL,
    state            TEXT NOT NULL CHECK (state IN ('pending', 'done', 'failed')), -- pending: nobody has looked for ingredients in it yet
    noted_at         DATETIME NOT NULL
);
CREATE INDEX idx_cooking_notes_improvisation ON cooking_notes(improvisation_id);

-- A timer belongs to the dish that was on the stove when somebody started it, also when they cook something else by the time it is over.
ALTER TABLE timers ADD COLUMN improvisation_id INTEGER REFERENCES improvisations(recipe_id) ON DELETE SET NULL;
