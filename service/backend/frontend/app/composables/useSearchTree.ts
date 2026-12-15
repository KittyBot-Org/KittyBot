import type { SearchKind } from "~/composables/useSongSearch";
import type { Collection, SearchResult, Track } from "~/utils/types";

// SearchRow is a line of the results: a song, an album, artist or playlist, or with parent a song inside of one.
export type SearchRow = { key: string; track: Track; parent?: Collection; collection?: undefined } | { key: string; collection: Collection; track?: undefined; parent?: undefined };

const collectionKey = (collection: Collection) => `collection ${collection.url}`;
const childKey = (collection: Collection, index: number) => `song ${index} of ${collection.url}`;

// useSearchTree lists search results as a tree: albums, artists and playlists open to their songs, which load then. Songs
// and whole collections can be selected; selecting every song of a collection is the same as selecting it.
export function useSearchTree(results: Ref<SearchResult | null>, kind: Ref<SearchKind>, loadSongs: (collection: Collection) => Promise<Track[] | undefined>) {
  const children = ref(new Map<string, Track[]>());
  const expanded = ref(new Set<string>());
  const loading = ref(new Set<string>());
  // The keys of what is selected. A fully selected collection is in here itself, without its songs.
  const selected = ref(new Set<string>());
  let anchor: string | null = null;

  watch(results, () => {
    children.value.clear();
    expanded.value.clear();
    clear();
  });

  // Every kind comes sorted by how well it matches, so the single list takes turns: a few songs, then the next artist,
  // album and playlist. That keeps the best of each on top.
  const songsPerTurn = 3;
  const songs = computed<SearchRow[]>(() => (results.value?.tracks ?? []).map((track, index) => ({ key: `song ${index}`, track })));
  const ofType = (type: Collection["type"]): SearchRow[] =>
    (results.value?.collections ?? []).filter((item) => item.type === type).map((collection) => ({ key: collectionKey(collection), collection }));
  const everything = computed(() => {
    const left = [...songs.value];
    const others = [ofType("artist"), ofType("album"), ofType("playlist")];
    const mixed: SearchRow[] = [];
    while (left.length || others.some((list) => list.length)) {
      mixed.push(...left.splice(0, songsPerTurn), ...others.flatMap((list) => list.splice(0, 1)));
    }
    return mixed;
  });
  const top = computed(() => {
    if (kind.value === "all" || !results.value?.collections?.length) return everything.value;
    return kind.value === "song" ? songs.value : ofType(kind.value);
  });

  const childRows = (collection: Collection): SearchRow[] =>
    (children.value.get(collection.url) ?? []).map((track, index) => ({ key: childKey(collection, index), track, parent: collection }));
  const rows = computed(() => top.value.flatMap((row) => (row.collection && expanded.value.has(row.collection.url) ? [row, ...childRows(row.collection)] : [row])));

  // load gets the songs of a collection, once.
  async function load(collection: Collection) {
    const loaded = children.value.get(collection.url);
    if (loaded) return loaded;
    const from = results.value;
    loading.value.add(collection.url);
    const found = await loadSongs(collection);
    loading.value.delete(collection.url);
    // A new search may have replaced the results meanwhile.
    if (found && results.value === from) children.value.set(collection.url, found);
    return found;
  }

  async function toggleExpanded(collection: Collection) {
    if (expanded.value.delete(collection.url)) return;
    if (await load(collection)) expanded.value.add(collection.url);
  }

  const isExpanded = (collection: Collection) => expanded.value.has(collection.url);
  const isLoading = (collection: Collection) => loading.value.has(collection.url);

  function isSelected(row: SearchRow) {
    return selected.value.has(row.key) || (!!row.parent && selected.value.has(collectionKey(row.parent)));
  }

  // isPartial is whether only some songs of a collection are selected.
  function isPartial(collection: Collection) {
    return childRows(collection).some((row) => selected.value.has(row.key));
  }

  function set(row: SearchRow, on: boolean) {
    const collection = row.collection ?? row.parent;
    if (!collection) {
      if (on) selected.value.add(row.key);
      else selected.value.delete(row.key);
      return;
    }
    // Work out which of its songs are selected then, and keep the collection itself instead of all of them.
    const whole = collectionKey(collection);
    const siblings = childRows(collection);
    const chosen = row.collection ? [] : siblings.filter((item) => (item.key === row.key ? on : isSelected(item)));
    siblings.forEach((item) => selected.value.delete(item.key));
    selected.value.delete(whole);
    if (row.collection ? on : chosen.length === siblings.length) selected.value.add(whole);
    else chosen.forEach((item) => selected.value.add(item.key));
  }

  // Shift-click selects everything from the last clicked row.
  function toggle(row: SearchRow, event?: MouseEvent) {
    const to = rows.value.findIndex((item) => item.key === row.key);
    const from = event?.shiftKey ? rows.value.findIndex((item) => item.key === anchor) : -1;
    if (from >= 0) rows.value.slice(Math.min(from, to), Math.max(from, to) + 1).forEach((item) => set(item, true));
    else set(row, !isSelected(row));
    anchor = row.key;
  }

  function clear() {
    selected.value.clear();
    anchor = null;
  }

  // Selecting all in the mixed list only takes the songs: with every playlist it would be thousands.
  const selectable = computed(() => (kind.value === "all" ? songs.value : top.value));
  const selectAll = () => selectable.value.forEach((row) => set(row, true));

  const count = computed(() => selected.value.size);
  const total = computed(() => rows.value.length);
  const allSelected = computed(() => count.value > 0 && selectable.value.length > 0 && selectable.value.every(isSelected));

  // selectedTracks gets every selected song in order, loading the collections that weren't opened. It is undefined when
  // one couldn't be loaded.
  async function selectedTracks() {
    const tracks: Track[] = [];
    // Kept from here on, since it can change while loading.
    const keys = new Set(selected.value);
    for (const row of everything.value) {
      if (row.track) {
        if (keys.has(row.key)) tracks.push(row.track);
      } else if (keys.has(row.key)) {
        const found = await load(row.collection);
        if (!found) return undefined;
        tracks.push(...found);
      } else {
        tracks.push(...childRows(row.collection).flatMap((item) => (item.track && keys.has(item.key) ? [item.track] : [])));
      }
    }
    return tracks;
  }

  const resolving = computed(() => loading.value.size > 0);

  return { rows, load, toggleExpanded, isExpanded, isLoading, isSelected, isPartial, toggle, clear, selectAll, count, total, allSelected, selectedTracks, resolving };
}

export type SearchTree = ReturnType<typeof useSearchTree>;
