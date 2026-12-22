<script setup lang="ts">
import type { SearchTree } from "~/composables/useSearchTree";
import type { SearchKind } from "~/composables/useSongSearch";
import type { Collection, SearchResult } from "~/utils/types";

// SearchResults lists what a search found, everything in one list or only one kind of it. Albums, artists and playlists
// open to their songs. The page fills in the buttons of the rows, and the ones for everything selected. When a search
// only found songs there is nothing to pick from.
const props = defineProps<{ results: SearchResult; tree: SearchTree; listClass?: string }>();
const kind = defineModel<SearchKind>("kind", { required: true });

const kinds = [
  { value: "all", label: "All", icon: "i-lucide-layers" },
  { value: "song", label: "Songs", icon: "i-lucide-music" },
  { value: "album", label: "Albums", icon: "i-lucide-disc-album" },
  { value: "artist", label: "Artists", icon: "i-lucide-mic-vocal" },
  { value: "playlist", label: "Playlists", icon: "i-lucide-list-music" },
] as const;
const typeNames = { album: "Album", artist: "Artist", playlist: "Playlist" };
const collections = computed(() => props.results.collections ?? []);
const found = computed(() =>
  kinds.filter((item) => item.value === "all" || (item.value === "song" ? props.results.tracks.length : collections.value.some((collection) => collection.type === item.value))),
);

const typeIcon = (type: Collection["type"]) => kinds.find((item) => item.value === type)!.icon;

function details(collection: Collection) {
  const count = collection.tracks ? `${collection.tracks} ${collection.tracks === 1 ? "song" : "songs"}` : "";
  // Between songs a row has to say what it is, next to its icon.
  return [kind.value === "all" ? typeNames[collection.type] : "", collection.author, count].filter(Boolean).join(" · ");
}
</script>

<template>
  <div>
    <div v-if="collections.length" class="mb-3 flex flex-wrap gap-1" role="group" aria-label="What to show">
      <UButton
        v-for="item in found"
        :key="item.value"
        size="xs"
        :icon="item.icon"
        :label="item.label"
        :color="kind === item.value ? 'primary' : 'neutral'"
        :variant="kind === item.value ? 'subtle' : 'ghost'"
        :aria-pressed="kind === item.value"
        @click="kind = item.value"
      />
    </div>
    <SelectionBar :selection="tree"><slot name="selected" /></SelectionBar>
    <p v-if="!tree.rows.value.length" class="text-sm text-muted">No results.</p>
    <ul v-else class="scroll-list pr-1" :class="listClass">
      <!-- The songs of an open album, artist or playlist are set in, along a line. -->
      <li v-for="row in tree.rows.value" :key="row.key" class="py-0.5" :class="{ 'ml-5 border-l border-accented pl-3': row.parent }">
        <TrackItem v-if="row.track" :track="row.track" selectable :selected="tree.isSelected(row)" @select="tree.toggle(row, $event)">
          <slot name="song" :track="row.track" />
        </TrackItem>
        <div
          v-else
          class="flex min-w-0 items-center gap-2 rounded-md px-2 py-1 transition-colors sm:gap-3"
          :class="tree.isSelected(row) ? 'bg-primary/10' : 'hover:bg-elevated/50'"
        >
          <button
            type="button"
            role="checkbox"
            :aria-checked="tree.isSelected(row) ? 'true' : tree.isPartial(row.collection) ? 'mixed' : 'false'"
            :aria-label="`Select ${row.collection.name}`"
            class="flex shrink-0 items-center p-1"
            :class="tree.isSelected(row) || tree.isPartial(row.collection) ? 'text-primary' : 'text-dimmed hover:text-default'"
            @click="tree.toggle(row, $event)"
          >
            <UIcon :name="tree.isSelected(row) ? 'i-lucide-square-check' : tree.isPartial(row.collection) ? 'i-lucide-square-minus' : 'i-lucide-square'" class="size-4" />
          </button>
          <!-- As tall as two lines of text, since artists only have one when nothing else is listed. -->
          <button
            type="button"
            class="flex min-h-11 min-w-0 flex-1 items-center gap-2 text-left sm:gap-3"
            :aria-expanded="tree.isExpanded(row.collection)"
            :disabled="tree.isLoading(row.collection)"
            @click="tree.toggleExpanded(row.collection)"
          >
            <img
              v-if="row.collection.artwork_url"
              :src="row.collection.artwork_url"
              alt=""
              class="size-10 shrink-0 object-cover"
              :class="row.collection.type === 'artist' ? 'rounded-full' : 'rounded'"
              loading="lazy"
              referrerpolicy="no-referrer"
            />
            <span v-else class="flex size-10 shrink-0 items-center justify-center rounded bg-elevated">
              <UIcon :name="typeIcon(row.collection.type)" class="size-5 text-dimmed" />
            </span>
            <span class="min-w-0 flex-1">
              <span class="block truncate font-medium">{{ row.collection.name }}</span>
              <span v-if="details(row.collection)" class="flex items-center gap-1.5 text-sm text-muted">
                <UIcon v-if="kind === 'all'" :name="typeIcon(row.collection.type)" class="size-4 shrink-0 text-primary" />
                <span class="truncate">{{ details(row.collection) }}</span>
              </span>
            </span>
            <UIcon v-if="tree.isLoading(row.collection)" name="i-lucide-loader-circle" class="size-4 shrink-0 animate-spin text-dimmed" />
            <UIcon v-else name="i-lucide-chevron-right" class="size-4 shrink-0 text-dimmed transition-transform" :class="{ 'rotate-90': tree.isExpanded(row.collection) }" />
          </button>
          <slot name="collection" :collection="row.collection" />
        </div>
      </li>
    </ul>
  </div>
</template>
