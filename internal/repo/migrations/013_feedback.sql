-- What people say about the app itself. It is only collected here, to plan work from it later.
CREATE TABLE feedback (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    text       TEXT NOT NULL,
    source     TEXT NOT NULL CHECK (source IN ('app', 'telegram')),
    sender     TEXT NOT NULL DEFAULT '', -- first name, only known from Telegram
    page       TEXT NOT NULL DEFAULT '', -- what the screen showed, such as '#cook/12'
    created_at DATETIME NOT NULL
);
