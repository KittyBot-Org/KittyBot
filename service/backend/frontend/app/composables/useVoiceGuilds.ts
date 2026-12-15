import type { VoiceGuild } from "~/utils/types";

// useVoiceGuilds lists the servers where the user or KittyBot is in a voice channel. People hop channels, so it checks again now
// and then and whenever the tab comes back into view.
export function useVoiceGuilds() {
  const result = useFetch<VoiceGuild[]>("/api/me/voice", { key: "voice-guilds", lazy: true, server: false, default: () => [] });
  let timer: ReturnType<typeof setInterval> | undefined;
  const onVisible = () => document.visibilityState === "visible" && result.refresh();
  onMounted(() => {
    timer = setInterval(() => document.visibilityState === "visible" && result.refresh(), 15_000);
    document.addEventListener("visibilitychange", onVisible);
  });
  onBeforeUnmount(() => {
    clearInterval(timer);
    document.removeEventListener("visibilitychange", onVisible);
  });
  return result;
}
