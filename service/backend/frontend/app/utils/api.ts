// FailedRequest is what $fetch and useFetch have in common when a request fails. They use different error classes.
interface FailedRequest {
  data?: unknown;
  statusCode?: number;
}

function failedRequest(error: unknown): FailedRequest | undefined {
  return error instanceof Error ? (error as FailedRequest) : undefined;
}

// errorMessage is the message the backend sent with a failed request, or a generic one.
export function errorMessage(error: unknown): string {
  const failed = failedRequest(error);
  const message = (failed?.data as { error?: unknown } | undefined)?.error;
  if (typeof message === "string" && message) {
    return message;
  }
  if (failed?.statusCode === 502 || failed?.statusCode === 503 || failed?.statusCode === 504) {
    return "KittyBot's website can't be reached right now, please try again later";
  }
  return "Something went wrong, please try again";
}

// errorStatus is the HTTP status of a failed request, 0 when it never got an answer.
export function errorStatus(error: unknown): number {
  return failedRequest(error)?.statusCode ?? 0;
}

// loginURL starts a Discord login that comes back to path.
export function loginURL(path: string): string {
  return `/auth/login?rd=${encodeURIComponent(path)}`;
}

// formatDuration formats milliseconds like 3:07 or 1:02:03.
export function formatDuration(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const seconds = total % 60;
  const pad = (n: number) => n.toString().padStart(2, "0");
  return hours > 0 ? `${hours}:${pad(minutes)}:${pad(seconds)}` : `${minutes}:${pad(seconds)}`;
}

// formatUptime says how long ago something started in its two biggest units, like "3 days 4 hours".
export function formatUptime(since: string, now = Date.now()): string {
  let seconds = Math.max(0, Math.floor((now - new Date(since).getTime()) / 1000));
  const parts: string[] = [];
  for (const [unit, length] of [["day", 86400], ["hour", 3600], ["minute", 60]] as const) {
    const count = Math.floor(seconds / length);
    seconds %= length;
    if (count > 0) parts.push(`${count} ${unit}${count === 1 ? "" : "s"}`);
  }
  return parts.slice(0, 2).join(" ") || "less than a minute";
}

export function formatDate(value: string): string {
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

// roleColor turns a Discord role color into CSS, or undefined for roles without one.
export function roleColor(color: number): string | undefined {
  return color ? `#${color.toString(16).padStart(6, "0")}` : undefined;
}
