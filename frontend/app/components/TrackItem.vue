<script setup lang="ts">
import type { Track, User } from "~/utils/types";

// A selectable row gets a checkbox; select passes the click on, for shift-click ranges.
defineProps<{ track: Track; requester?: User; index?: number; selectable?: boolean; selected?: boolean }>();
const emit = defineEmits<{ select: [event: MouseEvent] }>();
</script>

<template>
  <!-- Selectable rows get room around them, so a selected row's tint doesn't sit flush against the checkbox. -->
  <div
    class="flex min-w-0 items-center gap-2 rounded-md sm:gap-3 @max-lg:gap-2"
    :class="selectable ? ['px-2 py-1 transition-colors', selected ? 'bg-primary/10' : 'hover:bg-elevated/50'] : []"
  >
    <button
      v-if="selectable"
      type="button"
      role="checkbox"
      :aria-checked="selected"
      :aria-label="`Select ${track.title}`"
      class="flex shrink-0 items-center p-1"
      :class="selected ? 'text-primary' : 'text-dimmed hover:text-default'"
      @click="emit('select', $event)"
    >
      <UIcon :name="selected ? 'i-lucide-square-check' : 'i-lucide-square'" class="size-4" />
    </button>
    <span v-if="index !== undefined" class="w-6 shrink-0 text-right text-sm tabular-nums text-dimmed max-sm:hidden @max-lg:hidden">{{ index + 1 }}</span>
    <img v-if="track.artwork_url" :src="track.artwork_url" alt="" class="size-10 shrink-0 rounded object-cover" loading="lazy" referrerpolicy="no-referrer" />
    <div v-else class="flex size-10 shrink-0 items-center justify-center rounded bg-elevated">
      <UIcon name="i-lucide-music" class="size-5 text-dimmed" />
    </div>
    <div class="min-w-0 flex-1">
      <a v-if="track.uri" :href="track.uri" target="_blank" rel="noopener" class="block truncate font-medium hover:underline">{{ track.title }}</a>
      <span v-else class="block truncate font-medium">{{ track.title }}</span>
      <span class="block truncate text-sm text-muted">
        <a v-if="track.artist_url" :href="track.artist_url" target="_blank" rel="noopener" class="hover:underline">{{ track.author }}</a>
        <template v-else>{{ track.author }}</template>
        <template v-if="track.album_name">
          ·
          <a v-if="track.album_url" :href="track.album_url" target="_blank" rel="noopener" class="hover:underline">{{ track.album_name }}</a>
          <template v-else>{{ track.album_name }}</template>
        </template>
        <template v-if="requester"> · added by {{ requester.name }}</template>
      </span>
    </div>
    <span class="shrink-0 text-sm tabular-nums text-muted">{{ track.is_stream ? "Live" : formatDuration(track.length) }}</span>
    <slot />
  </div>
</template>
