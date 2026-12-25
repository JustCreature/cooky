-- The story of each day, so that every screen shows the same one and Gemini is asked once.
CREATE TABLE memory_days (
    day             TEXT PRIMARY KEY, -- YYYY-MM-DD
    note_id         INTEGER NOT NULL REFERENCES memory_notes(id) ON DELETE CASCADE,
    story           TEXT NOT NULL
);

-- Files from data/memories are read once, so a memory that was deleted in the app stays deleted.
CREATE TABLE memory_files (
    name            TEXT PRIMARY KEY
);
