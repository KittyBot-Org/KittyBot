<script setup lang="ts">
import type { Collection, SearchResult } from "~/utils/types";

// SearchCollections picks what of the search results to show, and lists the albums, artists or playlists among them.
// The songs are up to the page. It shows nothing when a search only found songs.
const props = defineProps<{ results: SearchResult; loading: boolean }>();
const emit = defineEmits<{ open: [collection: Collection] }>();
const kind = defineModel<"song" | Collection["type"]>("kind", { required: true });

const kinds = [
  { value: "song", label: "Songs", icon: "i-lucide-music" },
  { value: "album", label: "Albums", icon: "i-lucide-disc-album" },
  { value: "artist", label: "Artists", icon: "i-lucide-mic-vocal" },
  { value: "playlist", label: "Playlists", icon: "i-lucide-list-music" },
] as const;
const collections = computed(() => props.results.collections ?? []);
const found = computed(() => kinds.filter((item) => item.value === "song" || collections.value.some((collection) => collection.type === item.value)));
const shown = computed(() => collections.value.filter((collection) => collection.type === kind.value));

function details(collection: Collection) {
  const count = collection.tracks ? `${collection.tracks} ${collection.tracks === 1 ? "song" : "songs"}` : "";
  return [collection.author, count].filter(Boolean).join(" · ");
}
</script>

<template>
  <div v-if="collections.length" class="mb-3">
    <div class="flex flex-wrap gap-1" role="group" aria-label="What to show">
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
    <ul v-if="shown.length" class="mt-3 space-y-1">
      <li v-for="collection in shown" :key="collection.url">
        <button
          type="button"
          class="flex w-full min-w-0 items-center gap-3 rounded-md px-2 py-1 text-left transition-colors hover:bg-elevated/50"
          :disabled="loading"
          @click="emit('open', collection)"
        >
          <img
            v-if="collection.artwork_url"
            :src="collection.artwork_url"
            alt=""
            class="size-10 shrink-0 object-cover"
            :class="collection.type === 'artist' ? 'rounded-full' : 'rounded'"
            loading="lazy"
            referrerpolicy="no-referrer"
          />
          <span v-else class="flex size-10 shrink-0 items-center justify-center rounded bg-elevated">
            <UIcon :name="kinds.find((item) => item.value === collection.type)!.icon" class="size-5 text-dimmed" />
          </span>
          <span class="min-w-0 flex-1">
            <span class="block truncate font-medium">{{ collection.name }}</span>
            <span v-if="details(collection)" class="block truncate text-sm text-muted">{{ details(collection) }}</span>
          </span>
          <UIcon name="i-lucide-chevron-right" class="size-4 shrink-0 text-dimmed" />
        </button>
      </li>
    </ul>
  </div>
</template>
