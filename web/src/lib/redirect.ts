const LOGIN_PATH = "/auth/login";

export function sanitizeRedirect(value: string | null | undefined): string {
  if (value == null) return "/";
  if (
    !value.startsWith("/") ||
    value.startsWith("//") ||
    value.startsWith("/\\")
  ) {
    return "/";
  }
  if (value.includes("://") || value.includes("\\")) return "/";
  if (
    value === LOGIN_PATH ||
    value.startsWith(`${LOGIN_PATH}?`) ||
    value.startsWith(`${LOGIN_PATH}#`)
  ) {
    return "/";
  }
  return value;
}

export function loginHref(redirectTo: string | null | undefined): string {
  const redirect = sanitizeRedirect(redirectTo);
  return `${LOGIN_PATH}?redirect=${encodeURIComponent(redirect)}`;
}
