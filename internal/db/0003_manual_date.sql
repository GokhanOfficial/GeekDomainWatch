-- The calendar day the user entered. manual_expires_at is derived from it and
-- the account's timezone.
ALTER TABLE domains ADD COLUMN manual_expiry_date TEXT;
