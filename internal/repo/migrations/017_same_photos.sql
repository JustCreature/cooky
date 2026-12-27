-- Whose memory it is. 'both' when two people have posted the same photo.
ALTER TABLE memory_notes ADD COLUMN person TEXT NOT NULL DEFAULT '' CHECK (person IN ('', 'person1', 'person2', 'both'));
-- What a file with many texts says about all of them, such as "Notes from our trips".
ALTER TABLE memory_notes ADD COLUMN description TEXT NOT NULL DEFAULT '';

-- What the photos look like, to recognise one that comes back from another source. Without a note, somebody has deleted its memory.
CREATE TABLE memory_photos (
    fingerprint     BLOB NOT NULL,
    note_id         INTEGER REFERENCES memory_notes(id) ON DELETE SET NULL
);
