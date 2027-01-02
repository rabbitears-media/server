// Wording and timing that more than one client shows or applies, so each says and does it alike.

/** The feature's name, a proper noun wherever it appears. */
export const WATCH_TOGETHER = "Watch Together";
export const PLAY_TOGETHER = "Play together";
export const MARK_WATCHED = "Mark as watched";
export const MARK_UNWATCHED = "Mark as unwatched";
export const DISMISS = "Dismiss";
export const START = "Start";
export const CONTINUE = "Continue";
export const REWATCH = "Rewatch";
export const TRY_AGAIN = "Try again";
export const NEXT_UP = "Next up";
export const CONTINUE_WATCHING = "Continue watching";
export const SHOW_SUBTITLES = "Show subtitles";
/** The profile's subtitle modes, as Account.subtitleMode names them, and what each is called. */
export const SUBTITLE_MODES = {
  always: "Always",
  foreign: "For foreign speech",
  never: "Never",
} as const;

/** How long a search box waits after the last keystroke before it searches. */
export const SEARCH_DEBOUNCE_MS = 300;
