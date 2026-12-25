-- How far the -1m / +1m taps moved the end. Without it, elapsed time cannot be derived from ends_at.
ALTER TABLE session_timers ADD COLUMN adjust_sec INTEGER NOT NULL DEFAULT 0;
