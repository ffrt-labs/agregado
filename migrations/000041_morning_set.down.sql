-- What the up migration cleared was wrong, so it stays cleared.
ALTER TABLE evening_sets DROP COLUMN reminder_claimed_at;
