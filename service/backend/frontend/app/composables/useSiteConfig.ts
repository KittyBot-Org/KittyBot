import type { SiteConfig } from "~/utils/types";

// useSiteConfig loads the links the backend is configured with, once.
export function useSiteConfig() {
  return useFetch<SiteConfig>("/api/config", { key: "site-config", lazy: true, server: false, dedupe: "defer", getCachedData: (key, nuxtApp) => nuxtApp.payload.data[key] });
}
