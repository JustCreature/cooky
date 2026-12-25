-- The memory of each day, so that every screen shows the same one and all of them get their turn.
CREATE TABLE memory_days (
    day             TEXT PRIMARY KEY, -- YYYY-MM-DD
    note_id         INTEGER NOT NULL REFERENCES memory_notes(id) ON DELETE CASCADE,
    story           TEXT NOT NULL DEFAULT '' -- empty until Gemini has written it
);

-- Files from data/memories are read once, so a memory that was deleted in the app stays deleted.
CREATE TABLE memory_files (
    name            TEXT PRIMARY KEY
);
