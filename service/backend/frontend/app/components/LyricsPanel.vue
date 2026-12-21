<script setup lang="ts">
import type { Lyrics, Track } from "~/utils/types";

// The playing song's lyrics. Synced lyrics follow the song: the line being sung is highlighted and kept in view, and a
// click on a line seeks there.
const props = defineProps<{ track: Track; position: number; canSeek: boolean }>();
const emit = defineEmits<{ seek: [position: number] }>();

const lyrics = ref<Lyrics | null>(null);
const loading = ref(false);
const failed = ref("");
// The lyrics of songs seen before, so going back to a song or reopening the panel doesn't ask again.
const known = new Map<string, Lyrics | null>();

async function load(encoded: string | undefined) {
  failed.value = "";
  if (!encoded) {
    lyrics.value = null;
    return;
  }
  if (known.has(encoded)) {
    lyrics.value = known.get(encoded)!;
    return;
  }
  loading.value = true;
  lyrics.value = null;
  try {
    const response = await $fetch<{ lyrics: Lyrics | null }>("/api/lyrics", { query: { track: encoded } });
    known.set(encoded, response.lyrics);
    // Another song may have started meanwhile.
    if (props.track.encoded === encoded) lyrics.value = response.lyrics;
  } catch (err) {
    failed.value = errorMessage(err);
  } finally {
    loading.value = false;
  }
}
watch(() => props.track.encoded, load, { immediate: true });

const synced = computed(() => (lyrics.value?.lines.length ?? 0) > 0);

// current is the line being sung: the last one that started.
const current = computed(() => {
  const lines = lyrics.value?.lines ?? [];
  let index = -1;
  for (let i = 0; i < lines.length; i++) {
    if (lines[i]!.start > props.position) break;
    index = i;
  }
  return index;
});

const scroller = ref<HTMLElement | null>(null);
// Following along stops while the user scrolls themselves, and starts again a few seconds later.
let userScrolledAt = 0;
let scrollingByUs = false;
let scrollingTimer: ReturnType<typeof setTimeout> | undefined;
function onScroll() {
  if (!scrollingByUs) userScrolledAt = Date.now();
}
// A smooth scroll can take longer than any fixed time, so ours ends when the browser says it has; the timer is for
// browsers without scrollend.
function onScrollEnd() {
  clearTimeout(scrollingTimer);
  scrollingByUs = false;
}

// scrollToLine puts the line a third of the way down the panel, scrolling only the panel, never the page.
function scrollToLine(index: number, behavior: ScrollBehavior) {
  const box = scroller.value;
  // The lines are found by their index: refs collected in a v-for don't keep the lines' order.
  const line = box?.querySelector<HTMLElement>(`[data-line="${index}"]`);
  if (!box || !line) return;
  // offsetTop counts from the nearest positioned ancestor, not the panel, so measure against the panel itself.
  const top = line.getBoundingClientRect().top - box.getBoundingClientRect().top + box.scrollTop;
  scrollingByUs = true;
  clearTimeout(scrollingTimer);
  scrollingTimer = setTimeout(onScrollEnd, 1500);
  box.scrollTo({ top: top - box.clientHeight / 3, behavior });
}

watch(current, async (index) => {
  if (index < 0 || Date.now() - userScrolledAt < 4000) return;
  await nextTick();
  scrollToLine(index, "smooth");
});

// When the lyrics show up, after opening the panel or loading, they start at the line being sung, not the top.
watch(scroller, async (box) => {
  if (!box || current.value < 0) return;
  await nextTick();
  scrollToLine(current.value, "instant");
});

onBeforeUnmount(() => clearTimeout(scrollingTimer));

const source = computed(() => {
  const found = lyrics.value;
  if (!found) return "";
  const service = found.source ? sourceName(found.source) : "";
  if (found.provider && service && found.provider.toLowerCase() !== found.source.toLowerCase()) return `${found.provider} via ${service}`;
  return found.provider || service;
});
</script>

<template>
  <div class="flex min-h-0 flex-col gap-3">
    <div v-if="loading" class="space-y-2">
      <USkeleton v-for="i in 6" :key="i" class="h-5" :style="{ width: `${50 + ((i * 37) % 45)}%` }" />
    </div>
    <UAlert v-else-if="failed" color="warning" variant="subtle" icon="i-lucide-triangle-alert" :title="failed" />
    <div v-else-if="!lyrics" class="flex flex-col items-center gap-2 py-6 text-center">
      <UIcon name="i-lucide-mic-vocal" class="size-10 text-dimmed" />
      <p class="text-sm text-muted">Nobody has lyrics for this song.</p>
    </div>
    <template v-else>
      <div ref="scroller" class="max-h-96 overflow-y-auto pr-2" @scroll.passive="onScroll" @scrollend="onScrollEnd">
        <ol v-if="synced" class="space-y-1.5 py-2">
          <li v-for="(line, index) in lyrics.lines" :key="index" :data-line="index">
            <button
              type="button"
              class="w-full rounded-md px-2 py-0.5 text-left text-lg font-semibold transition-colors duration-300 enabled:hover:bg-elevated disabled:cursor-default"
              :class="index === current ? 'text-highlighted' : index < current ? 'text-muted' : 'text-dimmed'"
              :disabled="!canSeek"
              :aria-current="index === current ? 'true' : undefined"
              @click="emit('seek', line.start)"
            >
              {{ line.line || "♪" }}
            </button>
          </li>
        </ol>
        <p v-else class="whitespace-pre-line leading-relaxed">{{ lyrics.text }}</p>
      </div>
      <p v-if="source" class="text-xs text-dimmed">Lyrics from {{ source }}</p>
    </template>
  </div>
</template>
