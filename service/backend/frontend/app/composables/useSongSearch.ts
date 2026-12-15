import type { Collection, SearchResult } from "~/utils/types";

export const searchSources = [
  { label: "YouTube", value: "ytsearch" },
  { label: "YouTube Music", value: "ytmsearch" },
  { label: "SoundCloud", value: "scsearch" },
  { label: "Spotify", value: "spsearch" },
  { label: "Apple Music", value: "amsearch" },
  { label: "Deezer", value: "dzsearch" },
];

// useSongSearch finds songs, albums, artists and playlists by name, or loads the songs behind a link. It only finds
// them, playing or saving them is up to the page.
export function useSongSearch() {
  const query = ref("");
  // The search source sticks between visits.
  const source = useCookie("player-search-source", { default: () => "ytsearch", maxAge: 60 * 60 * 24 * 365, sameSite: "lax" });
  const results = ref<SearchResult | null>(null);
  // The results an album, artist or playlist was opened from, to go back to.
  const previous = ref<SearchResult | null>(null);
  // What of the results to show.
  const kind = ref<"song" | Collection["type"]>("song");
  const { run, pending: searching } = useApiAction();

  const isURL = computed(() => /^https?:\/\//i.test(query.value.trim()));

  const find = (q: string) => run(() => $fetch<SearchResult>("/api/search", { query: { q, source: source.value } }));

  async function search() {
    const q = query.value.trim();
    if (!q) {
      return;
    }
    const found = await find(q);
    results.value = found ? { ...found, url: isURL.value ? q : undefined } : null;
    previous.value = null;
    kind.value = "song";
  }

  // open shows the songs of a found album, artist or playlist.
  async function open(collection: Collection) {
    const songs = await find(collection.url);
    if (!songs) {
      return;
    }
    previous.value = results.value;
    results.value = { ...songs, playlist: songs.playlist || collection.name, url: collection.url };
  }

  function back() {
    results.value = previous.value;
    previous.value = null;
  }

  function clear() {
    query.value = "";
    results.value = null;
    previous.value = null;
    kind.value = "song";
  }

  return { query, source, results, previous, kind, searching, isURL, search, open, back, clear };
}
