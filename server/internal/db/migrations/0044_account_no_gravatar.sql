-- Whether an adult hides their Gravatar picture even while the server's
-- gravatar setting is on. Every existing and new account shows it; kids
-- ignore it.

ALTER TABLE account ADD COLUMN no_gravatar INTEGER NOT NULL DEFAULT 0 CHECK (no_gravatar IN (0, 1));
