const savedMonths = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
] as const;

// formatLastSaved renders a timestamp in the viewer's local time as
// "11 Dec 20:00".
export function formatLastSaved(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  const day = date.getDate();
  const month = savedMonths[date.getMonth()];
  const hours = String(date.getHours()).padStart(2, "0");
  const minutes = String(date.getMinutes()).padStart(2, "0");
  return `${day} ${month} ${hours}:${minutes}`;
}

// formatDayMonth renders a timestamp in the viewer's local time as "11 Dec".
export function formatDayMonth(value: string): string | null {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return null;
  return `${date.getDate()} ${savedMonths[date.getMonth()]}`;
}

export function formatDate(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return new Intl.DateTimeFormat(undefined, { dateStyle: "medium" }).format(
    date,
  );
}

const zoned = new Map<string, Intl.DateTimeFormat>();
let utcFormat: Intl.DateTimeFormat | undefined;

function zonedParts(date: Date, timeZone?: string) {
  const key = timeZone ?? "";
  let formatter = zoned.get(key);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat("en-US", {
      weekday: "short",
      day: "numeric",
      month: "short",
      year: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
      timeZoneName: "longOffset",
      ...(timeZone ? { timeZone } : {}),
    });
    zoned.set(key, formatter);
  }
  return formatter.formatToParts(date);
}

function utcParts(date: Date) {
  utcFormat ??= new Intl.DateTimeFormat("en-US", {
    timeZone: "UTC",
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  return utcFormat.formatToParts(date);
}

function field(
  parts: Intl.DateTimeFormatPart[],
  type: Intl.DateTimeFormatPart["type"],
) {
  return parts.find((part) => part.type === type)?.value ?? "";
}

function offsetLabel(name: string) {
  const zone = name.replace(/^GMT/, "UTC");
  if (zone === "UTC") return "UTC+00:00";
  const match = /^UTC([+-])(\d{1,2})(?::(\d{2}))?$/.exec(zone);
  if (!match?.[1] || !match[2]) return zone;
  return `UTC${match[1]}${match[2].padStart(2, "0")}:${match[3] ?? "00"}`;
}

// formatExactTime renders the viewer's local date and 24-hour time, that
// zone's offset at that moment, and the same instant in UTC.
export function formatExactTime(
  value: string,
  timeZone?: string,
): string | null {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return null;
  const local = zonedParts(date, timeZone);
  const utc = utcParts(date);
  const localText = `${field(local, "weekday")} ${field(local, "day")} ${field(local, "month")} ${field(local, "year")}, ${field(local, "hour")}:${field(local, "minute")}`;
  const utcText = `${field(utc, "year")}-${field(utc, "month")}-${field(utc, "day")} ${field(utc, "hour")}:${field(utc, "minute")} UTC`;
  return `${localText} (${offsetLabel(field(local, "timeZoneName"))}) · ${utcText}`;
}
