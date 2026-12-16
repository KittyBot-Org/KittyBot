import type { PlayerView } from "~/utils/types";

// usePlayer follows a guild's player live over server-sent events, and sends it commands.
export function usePlayer(guildID: Ref<string>) {
  const view = ref<PlayerView | null>(null);
  // receivedAt is when view arrived; the bot sends the position as of sending it.
  const receivedAt = ref(0);
  const connected = ref(false);
  const error = ref<string | null>(null);
  const now = ref(performance.now());

  let source: EventSource | null = null;
  let retry: ReturnType<typeof setTimeout> | null = null;
  let retryDelay = 1000;
  let ticker: ReturnType<typeof setInterval> | null = null;

  function update(next: PlayerView) {
    view.value = next;
    receivedAt.value = performance.now();
    now.value = receivedAt.value;
  }

  function connect() {
    close();
    source = new EventSource(`/api/guilds/${guildID.value}/player/events`);
    source.addEventListener("player", (event) => {
      connected.value = true;
      error.value = null;
      retryDelay = 1000;
      update(JSON.parse((event as MessageEvent).data));
    });
    source.onerror = () => {
      connected.value = false;
      // The browser retries on its own unless the backend refused the stream; then retry slower ourselves.
      if (source?.readyState === EventSource.CLOSED) {
        error.value = "Lost the connection to KittyBot, reconnecting…";
        retry = setTimeout(connect, retryDelay);
        retryDelay = Math.min(retryDelay * 2, 30000);
      }
    };
  }

  function close() {
    source?.close();
    source = null;
    if (retry) {
      clearTimeout(retry);
      retry = null;
    }
  }

  onMounted(() => {
    connect();
    ticker = setInterval(() => {
      now.value = performance.now();
    }, 500);
  });
  onBeforeUnmount(() => {
    close();
    if (ticker) {
      clearInterval(ticker);
    }
  });
  watch(guildID, connect);

  // position is where the track is now, in milliseconds.
  const position = computed(() => {
    const player = view.value?.player;
    if (!player?.track) {
      return 0;
    }
    // The speed filter moves through the song faster or slower. The bot sends again once a new speed is heard.
    const elapsed = player.paused ? 0 : (now.value - receivedAt.value) * (player.speed ?? 1);
    return Math.min(player.position + elapsed, player.track.length);
  });

  const { run, pending } = useApiAction();
  const toast = useToast();

  async function command(action: string, body: Record<string, unknown> = {}) {
    const asksDJ = !!view.value?.player?.dj?.active && !view.value.viewer_dj;
    const result = await run(() => $fetch<{ message: string; view: PlayerView }>(`/api/guilds/${guildID.value}/player/${action}`, { method: "POST", body }));
    if (result) {
      update(result.view);
      // The player shows what most commands did. A like it doesn't show, nor that a DJ has to approve something first.
      if (result.message && (action === "like" || asksDJ)) {
        toast.add({ title: result.message, icon: "i-lucide-music" });
      }
    }
    return result;
  }

  return { view, position, connected, error, pending, command };
}
