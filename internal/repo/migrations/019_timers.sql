-- Timers that do not belong to a recipe. Without ends_at, a timer counts up until somebody stops it.
CREATE TABLE timers (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    name       TEXT NOT NULL,
    started_at DATETIME NOT NULL,
    ends_at    DATETIME,
    stopped_at DATETIME,
    notified   INTEGER NOT NULL DEFAULT 0
);
