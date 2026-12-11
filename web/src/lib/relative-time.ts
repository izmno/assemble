import { formatDate } from "@/lib/format";

const minute = 60_000;
const hour = 60 * minute;
const day = 24 * hour;

// formatRelativeTime renders when an item was added, for example "2 min ago"
// or "yesterday". now is injectable so tests can pin the clock.
export function formatRelativeTime(
  value: string,
  now: Date = new Date(),
): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const diff = now.getTime() - date.getTime();
  if (diff < minute) return "just now";

  const startToday = new Date(
    now.getFullYear(),
    now.getMonth(),
    now.getDate(),
  ).getTime();
  const startDate = new Date(
    date.getFullYear(),
    date.getMonth(),
    date.getDate(),
  ).getTime();
  const calendarDays = Math.round((startToday - startDate) / day);
  if (calendarDays <= 0) {
    if (diff < hour) {
      return `${Math.floor(diff / minute)} min ago`;
    }
    return `${Math.floor(diff / hour)} hr ago`;
  }
  if (calendarDays === 1) return "yesterday";
  if (calendarDays < 7) return `${calendarDays} days ago`;
  return formatDate(value);
}
