-- People change recipes while they cook. A locked one is safe from that until somebody opens the lock on the screen.
ALTER TABLE recipes ADD COLUMN is_locked INTEGER NOT NULL DEFAULT 0;

-- A step keeps its timer when others move around it. The steps that exist have the number of their place as id.
ALTER TABLE session_timers ADD COLUMN step_id INTEGER NOT NULL DEFAULT 0;
UPDATE session_timers SET step_id = step_num;

-- What a recipe was before each change, so that people can take it back.
CREATE TABLE recipe_versions (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    recipe_id    INTEGER NOT NULL REFERENCES recipes(id) ON DELETE CASCADE,
    content_json TEXT NOT NULL,
    created_at   DATETIME NOT NULL
);
CREATE INDEX idx_recipe_versions_recipe ON recipe_versions(recipe_id);
