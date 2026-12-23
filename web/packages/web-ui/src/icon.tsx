import { LUCIDE_ICONS, type LucideIconName } from "./lucide-icons.gen";

/**
 * A Lucide icon from lucide-icons.json, drawn in the current color. text is drawn centered on it,
 * as a skip button's seconds are.
 */
export function Icon({
  name,
  size = 20,
  text,
}: {
  name: LucideIconName;
  size?: number;
  text?: string;
}) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {LUCIDE_ICONS[name].map(([Tag, attrs], i) => (
        <Tag key={i} {...attrs} />
      ))}
      {text ? (
        <text
          x={12}
          y={12}
          textAnchor="middle"
          dominantBaseline="central"
          fontSize={8}
          fontWeight={700}
          fill="currentColor"
          stroke="none"
        >
          {text}
        </text>
      ) : null}
    </svg>
  );
}

/** The brand mark: rabbit ears over a set. */
export function Logo({ size = 24 }: { size?: number }) {
  return (
    <svg
      viewBox="0 0 24 24"
      width={size}
      height={size}
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      style={{ color: "var(--amber)" }}
    >
      <path d="M12 13 6 3M12 13l6-10" />
      <rect x={4} y={13} width={16} height={8} rx={2} />
    </svg>
  );
}
