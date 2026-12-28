-- What is left of a countdown that does not run: somebody has paused it, or not started it yet.
ALTER TABLE timers ADD COLUMN left_seconds INTEGER;

-- People want to hear about a timer before it is over, when this many seconds are left. Then warn_at is the moment, until they have heard it.
ALTER TABLE timers ADD COLUMN warn_seconds INTEGER NOT NULL DEFAULT 0;
ALTER TABLE timers ADD COLUMN warn_at DATETIME;
ALTER TABLE session_timers ADD COLUMN warn_sec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE session_timers ADD COLUMN warn_at DATETIME;
