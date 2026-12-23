// Which section of Settings, which page of it and which id an address names.
import type { LucideIconName } from "@rabbit-ears/web-ui";

export const SECTIONS = {
  browsing: { label: "Browsing", icon: "layout-grid" },
  playback: { label: "Playback", icon: "circle-play" },
  account: { label: "Account", icon: "circle-user-round" },
  friends: { label: "Friends", icon: "users-round" },
  household: { label: "Household", icon: "house" },
  "this-browser": { label: "This device", icon: "monitor-smartphone" },
  credits: { label: "Credits", icon: "scroll-text" },
  troubleshooting: { label: "Troubleshooting", icon: "wrench" },
  "whats-new": { label: "What’s new", icon: "sparkles" },
} as const satisfies Record<string, { label: string; icon: LucideIconName }>;
export type Section = keyof typeof SECTIONS;
/** The sections of the list, in the groups it rules apart, each group alphabetical. */
export const GROUPS: readonly (readonly Section[])[] = [
  ["browsing", "playback"],
  ["account", "friends", "household", "this-browser"],
  ["credits", "troubleshooting", "whats-new"],
];
/** The sections of a kid's Settings; each sets only what is the kid's own. */
export const KID_SECTIONS: readonly Section[] = [
  "browsing",
  "playback",
  "account",
  "credits",
  "troubleshooting",
  "whats-new",
];
export type HouseholdPage = "add-kid" | "add-adult" | "kid";
export type Sub = "password" | "pin" | HouseholdPage;

const PAGES: Partial<Record<Section, readonly Sub[]>> = {
  account: ["password", "pin"],
  household: ["add-kid", "add-adult", "kid"],
};

/**
 * The section, its page and that page's id a /settings/<section>[/<page>[/<id>]] address
 * names, as its path segments after /settings. One named is picked; none, or one unknown, is
 * Browsing unpicked, which a phone-width window shows as the list of sections alone.
 */
export function prefsRoute(args: string[]): {
  section: Section;
  sub?: Sub;
  id?: string;
  picked: boolean;
} {
  const [s, page, id] = args;
  if (!(s in SECTIONS)) return { section: "browsing", picked: false };
  const section = s as Section;
  // A kid's page names the kid.
  const sub = PAGES[section]?.find((p) => p === page && (p !== "kid" || !!id));
  return { section, sub, id: sub === "kid" ? id : undefined, picked: true };
}
