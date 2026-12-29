-- What "undo" took back, so that "redo" can bring it again. The next change forgets it.
ALTER TABLE recipe_versions ADD COLUMN is_undone INTEGER NOT NULL DEFAULT 0;
