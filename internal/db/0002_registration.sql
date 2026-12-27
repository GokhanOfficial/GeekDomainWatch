-- User-specific values never enter the shared registry cache or check logs.
ALTER TABLE domains ADD COLUMN manual_expires_at INTEGER;
ALTER TABLE domains ADD COLUMN manual_registrar TEXT;
