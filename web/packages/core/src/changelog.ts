// What changed for users, by day, as the root changelog-*.json files hold it.

/**
 * One day's changes, at most 12 and the most important first, each a plain
 * sentence of at most 80 characters; the files list the days newest first.
 */
export type Entry = { date: string; changes: string[] };

const long = new Intl.DateTimeFormat("en-US", { dateStyle: "long", timeZone: "UTC" });

/** "December 5, 2026" for "2026-12-05", whatever the device's time zone. */
export const day = (date: string) => long.format(new Date(`${date}T00:00:00Z`));
