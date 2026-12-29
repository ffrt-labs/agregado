-- The Evening Set's one notification (#313). notification_claimed_at is when
-- n8n was told to send it, once an evening at most; notified_at is when n8n said
-- it went out, NULL when the send failed. Only an evening with the second can
-- count as ignored. The time and on or off are in settings (evening_notification).
ALTER TABLE evening_sets
    ADD COLUMN notification_claimed_at TIMESTAMPTZ,
    ADD COLUMN notified_at             TIMESTAMPTZ,
    ADD CHECK (notified_at IS NULL OR notification_claimed_at IS NOT NULL);
