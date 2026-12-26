// siteName is the source hostname without a leading "www.", or null when the
// value is not an http or https URL.
export function siteName(source: string): string | null {
  try {
    const url = new URL(source);
    if (url.protocol !== "http:" && url.protocol !== "https:") return null;
    if (url.hostname === "") return null;
    return url.hostname.replace(/^www\./i, "");
  } catch {
    return null;
  }
}
