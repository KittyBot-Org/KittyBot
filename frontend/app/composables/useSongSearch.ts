import type { Collection, SearchResult } from "~/utils/types";

export const searchSources = [
  { label: "YouTube", value: "ytsearch" },
  { label: "YouTube Music", value: "ytmsearch" },
  { label: "SoundCloud", value: "scsearch" },
  { label: "Spotify", value: "spsearch" },
  { label: "Apple Music", value: "amsearch" },
  { label: "Deezer", value: "dzsearch" },
];

// SearchKind is what of the results to show.
export type SearchKind = "all" | "song" | Collection["type"];

// useSongSearch finds songs, albums, artists and playlists by name, or loads the songs behind a link. It only finds
// them, playing or saving them is up to the page.
export function useSongSearch() {
  const query = ref("");
  // The search source sticks between visits.
  const source = useCookie("player-search-source", { default: () => "ytsearch", maxAge: 60 * 60 * 24 * 365, sameSite: "lax" });
  const results = ref<SearchResult | null>(null);
  // What of the results to show.
  const kind = ref<SearchKind>("all");
  const { run } = useApiAction();
  const searching = ref(false);

  const isURL = computed(() => /^https?:\/\//i.test(query.value.trim()));

  // Opening an album, artist or playlist has its own spinner, so it doesn't count as searching.
  const opening = useApiAction();
  const tree = useSearchTree(results, kind, async (collection) => {
    const found = await opening.run(() => $fetch<SearchResult>("/api/search", { query: { q: collection.url, source: source.value } }));
    return found?.tracks;
  });

  // Searching starts by itself a second after the last change. last is what was searched for already, and round tells
  // whether an answer is still the one wanted, since they can arrive in another order.
  const searchDelay = 1000;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let last = "";
  let round = 0;
  const wanted = () => `${isURL.value ? "" : source.value} ${query.value.trim()}`;

  watch([query, source], () => {
    clearTimeout(timer);
    if (!query.value.trim()) {
      reset();
    } else if (query.value.trim().length > 1 && wanted() !== last) {
      timer = setTimeout(search, searchDelay);
    }
  });
  onScopeDispose(() => clearTimeout(timer));

  async function search() {
    clearTimeout(timer);
    const q = query.value.trim();
    if (!q) {
      return;
    }
    const url = isURL.value ? q : undefined;
    const current = ++round;
    last = wanted();
    searching.value = true;
    const found = await run(() => $fetch<SearchResult>("/api/search", { query: { q, source: source.value } }));
    if (current !== round) {
      return;
    }
    searching.value = false;
    results.value = found ? { ...found, url } : null;
    kind.value = "all";
    // Trying the same again is fine after a failure.
    if (!found) last = "";
  }

  function reset() {
    // An answer still on its way isn't wanted any more.
    round++;
    last = "";
    searching.value = false;
    results.value = null;
    kind.value = "all";
  }

  function clear() {
    clearTimeout(timer);
    query.value = "";
    reset();
  }

  return { query, source, results, kind, tree, searching, isURL, search, clear };
}
