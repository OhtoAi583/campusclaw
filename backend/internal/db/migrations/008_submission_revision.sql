-- Expand only: existing queued payloads omit revision and therefore use 0.
ALTER TABLE submissions ADD COLUMN revision BIGINT UNSIGNED NOT NULL DEFAULT 0;
