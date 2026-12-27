-- When somebody has done something about it, and where: the address of a pull request.
ALTER TABLE feedback ADD COLUMN addressed_at DATETIME;
ALTER TABLE feedback ADD COLUMN pr_url TEXT NOT NULL DEFAULT '';
