-- Refresh metadata runs daily; an interval an admin set stays.
UPDATE task SET interval_seconds = 86400 WHERE kind = 'metadata' AND interval_seconds = 3600;
