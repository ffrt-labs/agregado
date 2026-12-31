-- The set is made in the morning and stays all day (ADR-0019, amended
-- 2026-12-31), with a reminder at 18:00 when it was not used.
-- reminder_claimed_at is when n8n was told to send that, once a set at most.
ALTER TABLE evening_sets ADD COLUMN reminder_claimed_at TIMESTAMPTZ;

-- The notifications so far were posted to an address that is no messaging
-- channel, so none arrived: they count neither as ignored nor as the start of
-- the trial.
UPDATE evening_sets SET notified_at = NULL;

-- A time chosen for the evening is no choice for the morning.
UPDATE settings SET value = jsonb_set(value, '{at}', '"08:15"')
WHERE key = 'evening_notification' AND jsonb_typeof(value) = 'object';
