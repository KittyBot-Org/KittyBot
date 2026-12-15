import { FetchError } from "ofetch";

// errorMessage is the message the backend sent with a failed request, or a generic one.
export function errorMessage(error: unknown): string {
  if (error instanceof FetchError) {
    const data = error.data as { error?: string } | undefined;
    if (data?.error) {
      return data.error;
    }
    if (error.statusCode === 502 || error.statusCode === 503 || error.statusCode === 504) {
      return "KittyBot's website can't be reached right now, please try again later";
    }
  }
  return "Something went wrong, please try again";
}

// errorStatus is the HTTP status of a failed request, 0 when it never got an answer.
export function errorStatus(error: unknown): number {
  return error instanceof FetchError ? (error.statusCode ?? 0) : 0;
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

export function formatDate(value: string): string {
  return new Date(value).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
}

// roleColor turns a Discord role color into CSS, or undefined for roles without one.
export function roleColor(color: number): string | undefined {
  return color ? `#${color.toString(16).padStart(6, "0")}` : undefined;
}
