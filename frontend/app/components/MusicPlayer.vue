<script setup lang="ts">
import type { Selection } from "~/composables/useSelection";
import type { Library, LibraryPlaylist, Proposal, QueueType, SearchResult, SharedPlaylist, Track } from "~/utils/types";

const guild = useGuild();
const guildID = computed(() => guild.value.id);
const { view, position, connected, error, pending, command } = usePlayer(guildID);

const player = computed(() => view.value?.player ?? null);
const track = computed(() => player.value?.track ?? null);
const inVoice = computed(() => !!view.value?.user_voice_channel_id);
// The user has to be in the bot's voice channel to control it, like with the slash commands.
const inBotChannel = computed(() => !player.value?.voice_channel_id || player.value.voice_channel_id === view.value?.user_voice_channel_id);
// Adding songs needs a voice channel too, the bot's if it is in one already.
const canPlay = computed(() => inVoice.value && inBotChannel.value);
const botChannelName = computed(() => (player.value?.voice_channel_id ? view.value?.channels[player.value.voice_channel_id] : undefined));
const userChannelName = computed(() => (view.value?.user_voice_channel_id ? view.value?.channels[view.value.user_voice_channel_id] : undefined));

function requester(item: Track) {
  return item.requester_id ? view.value?.users[item.requester_id] : undefined;
}

// DJ mode: while a DJ listens, what non-DJs do to the music becomes a proposal, which DJs approve or deny here.
const dj = computed(() => player.value?.dj ?? null);
const isDJ = computed(() => !!view.value?.viewer_dj);
const proposals = computed(() => dj.value?.proposals ?? []);
const djStatus = computed(() => {
  if (!dj.value?.enabled) {
    return "DJ mode is off, everyone can control the music.";
  }
  if (!dj.value.active) {
    return "DJ mode is on. It applies while a DJ is in the voice channel.";
  }
  return isDJ.value ? "You're listening as a DJ, so what others do to the music needs a DJ's approval." : "A DJ is listening, so what you do to the music is sent to them to approve.";
});
const muted = computed(() => dj.value?.muted ?? []);
// Votes: skipping, stopping and the like become a vote of the listeners while enough people listen. A DJ's or admin's
// vote passes one.
const votes = computed(() => player.value?.votes ?? []);
const votedFor = (vote: Proposal) => !!me.value && !!vote.voters?.includes(me.value.user.id);
// The queue has songs that are in it twice, which removing duplicates takes out.
const hasDuplicates = computed(() => {
  const seen = new Set<string>();
  return (player.value?.queue ?? []).some((item) => {
    const key = `${item.source_name}:${item.uri ?? item.title}`;
    if (seen.has(key)) {
      return true;
    }
    seen.add(key);
    return false;
  });
});
function proposer(proposal: { user_id: string }) {
  return view.value?.users[proposal.user_id];
}
const clock = (time: string) => new Date(time).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });

// Seeking and the volume follow the slider while it is dragged, and are sent when it is let go.
const seeking = ref<number | null>(null);
const shownPosition = computed(() => seeking.value ?? position.value);
async function seek(value: number | undefined) {
  if (value === undefined) {
    return;
  }
  await command("seek", { position: Math.round(value) });
  seeking.value = null;
}

// The playing song's chapters, with the one at the shown position, so it follows the slider while dragging.
const chapters = computed(() => player.value?.chapters ?? []);
const currentChapter = computed(() => {
  for (let i = chapters.value.length - 1; i >= 0; i--) {
    if (chapters.value[i]!.start <= shownPosition.value) {
      return i;
    }
  }
  return -1;
});
const chapterItems = computed(() =>
  chapters.value.map((chapter, i) => ({
    label: chapter.name || `Chapter ${i + 1}`,
    suffix: formatDuration(chapter.start),
    icon: i === currentChapter.value ? "i-lucide-play" : undefined,
    onSelect: () => command("seek", { position: chapter.start }),
  })),
);
// chapterMarks are where the chapters after the first start on the slider, in percent.
const chapterMarks = computed(() => {
  const length = track.value?.length ?? 0;
  return length > 0 ? chapters.value.slice(1).map((chapter) => (chapter.start / length) * 100) : [];
});

// The parts SponsorBlock skips, with where they are on the slider, in percent.
const segments = computed(() => player.value?.segments ?? []);
const segmentMarks = computed(() => {
  const length = track.value?.length ?? 0;
  if (length <= 0) {
    return [];
  }
  return segments.value.map((segment) => {
    const left = Math.min((segment.start / length) * 100, 100);
    return { left, width: Math.min((segment.end / length) * 100, 100) - left };
  });
});

const volume = ref<number | null>(null);
const shownVolume = computed(() => volume.value ?? player.value?.volume ?? 100);
async function setVolume(value: number | undefined) {
  if (value === undefined) {
    return;
  }
  await command("volume", { volume: value });
  volume.value = null;
}

const queueTypes: { value: QueueType; icon: string; label: string }[] = [
  { value: "normal", icon: "i-lucide-repeat", label: "Repeat off" },
  { value: "repeat_queue", icon: "i-lucide-repeat", label: "Repeat queue" },
  { value: "repeat_track", icon: "i-lucide-repeat-1", label: "Repeat song" },
];
const queueType = computed(() => queueTypes.find((type) => type.value === player.value?.queue_type) ?? queueTypes[0]!);
// Autoplay queues songs like the last one when the queue runs out.
function toggleAutoplay() {
  command("autoplay", { enabled: !player.value?.autoplay });
}

// The lyrics open under the controls, and follow the song when they're synced. Links with ?lyrics, like the one under
// the bot's lyrics in Discord, open them right away.
const lyricsOpen = ref(useRoute().query.lyrics !== undefined);

function cycleQueueType() {
  const index = queueTypes.findIndex((type) => type.value === queueType.value.value);
  command("queue_type", { queue_type: queueTypes[(index + 1) % queueTypes.length]!.value });
}

// Search and the library both add to the queue.
const tab = ref("search");
const tabs = [
  { label: "Search", value: "search", icon: "i-lucide-search" },
  { label: "Your library", value: "library", icon: "i-lucide-library" },
];
const { query, source, results, kind, tree, searching, isURL, search } = useSongSearch();

// Adding songs starts them right away when nothing is playing, and the buttons say which of both it is.
const addIcon = computed(() => (track.value ? "i-lucide-plus" : "i-lucide-play"));

const maxSongs = 500;

function play(tracks: Track[]) {
  return command("play", { encoded: tracks.map((item) => item.encoded).filter(Boolean) });
}

// playAll adds everything behind a link by that link, since a playlist can have more songs than fit in a request.
function playAll(found: SearchResult) {
  return found.url ? playQuery(found.url) : play(found.tracks);
}

// queueResults adds everything selected in the search results. The server takes 500 songs at a time.
async function queueResults() {
  const tracks = await tree.selectedTracks();
  if (!tracks?.length) return;
  for (let i = 0; i < tracks.length; i += maxSongs) {
    if (!(await play(tracks.slice(i, i + maxSongs)))) return;
  }
  tree.clear();
}

function playQuery(value: string) {
  return command("play", { query: value });
}

async function playFromLibrary(value: string) {
  // The bot saves what was played a moment after answering.
  if (await playQuery(value)) setTimeout(() => refreshNuxtData("library"), 1000);
}

const { data: library } = useFetch<Library>("/api/me/library", { lazy: true, server: false, immediate: false, key: "library" });
const libraryLoaded = ref(false);
// The playlists others shared with this server, shown next to the user's own.
const { data: serverPlaylists, execute: loadServerPlaylists } = useFetch<SharedPlaylist[]>(() => `/api/guilds/${guildID.value}/playlists`, {
  lazy: true,
  server: false,
  immediate: false,
  key: `server-playlists-${guildID.value}`,
});
function loadLibrary() {
  if (!libraryLoaded.value) {
    libraryLoaded.value = true;
    refreshNuxtData("library");
    loadServerPlaylists();
  }
}
watch(tab, (value) => {
  if (value !== "library") return;
  // What was played last changes all the time, so look again.
  if (libraryLoaded.value) refreshNuxtData("library");
  else loadLibrary();
});

// Playlists are made here from a name, or from the playing song or the whole queue. The songs come with their
// encoded track from the player, which is what plays them later.
const playlists = useApiAction();
const playlistDialog = reactive({ open: false, title: "", name: "", tracks: [] as Track[] });

function askPlaylistName(title: string, tracks: Track[] = []) {
  Object.assign(playlistDialog, { open: true, title, name: "", tracks });
}

async function createPlaylist() {
  const name = playlistDialog.name.trim();
  if (!name) return;
  const songs = playlistDialog.tracks.length ? ` with ${playlistDialog.tracks.length} ${playlistDialog.tracks.length === 1 ? "song" : "songs"}` : "";
  const created = await playlists.run(
    () => $fetch<LibraryPlaylist>("/api/me/playlists", { method: "POST", body: { name, tracks: playlistDialog.tracks.slice(0, maxSongs) } }),
    `Created playlist ${name}${songs}`,
  );
  if (created) {
    playlistDialog.open = false;
    libraryLoaded.value = true;
    await refreshNuxtData("library");
  }
}

// postToPlaylist adds songs to a playlist, as many at a time as the server takes.
async function postToPlaylist(id: number, tracks: Track[]) {
  for (let i = 0; i < tracks.length; i += maxSongs) {
    await $fetch(`/api/me/playlists/${id}/tracks`, { method: "POST", body: { tracks: tracks.slice(i, i + maxSongs) } });
  }
}

async function addToPlaylist(playlist: LibraryPlaylist, tracks: Track[]) {
  const added = await playlists.run(
    () => postToPlaylist(playlist.id, tracks),
    `Added ${tracks.length === 1 ? tracks[0]!.title : `${tracks.length} songs`} to ${playlist.name}`,
  );
  if (added !== undefined) await refreshNuxtData("library");
}

// playlistMenu is the menu of a playlist button: the user's playlists to add songs to, and a new one with them. The songs
// can also be a function that loads them once something is picked.
function playlistMenu(source: Track[] | (() => Promise<Track[] | undefined>)) {
  async function withSongs(action: (songs: Track[]) => unknown) {
    const songs = (typeof source === "function" ? await source() : source)?.filter((item) => item.encoded);
    if (songs?.length) await action(songs);
  }
  return [
    (library.value?.playlists ?? []).map((playlist) => ({ label: playlist.name, icon: "i-lucide-list-music", onSelect: () => withSongs((songs) => addToPlaylist(playlist, songs)) })),
    [
      {
        label: "New playlist…",
        icon: "i-lucide-list-plus",
        onSelect: () => withSongs((songs) => askPlaylistName(songs.length === 1 ? "New playlist with this song" : `New playlist with ${songs.length} songs`, songs)),
      },
    ],
  ];
}
const addToPlaylistItems = computed(() => (track.value ? playlistMenu([track.value]) : []));

// queueItemMenu has what doesn't fit beside a queued song in a narrow list.
function queueItemMenu(item: Track, index: number) {
  const last = (player.value?.queue.length ?? 0) - 1;
  const fixed = !inBotChannel.value || pending.value;
  return [
    [
      { label: "Move up", icon: "i-lucide-chevron-up", disabled: index === 0 || fixed, onSelect: () => command("queue_move", { index, to: index - 1 }) },
      { label: "Move down", icon: "i-lucide-chevron-down", disabled: index === last || fixed, onSelect: () => command("queue_move", { index, to: index + 1 }) },
    ],
    [{ label: "Add to playlist", icon: "i-lucide-list-plus", disabled: !item.encoded, children: playlistMenu([item]) }],
    [{ label: "Remove", icon: "i-lucide-x", color: "error" as const, disabled: fixed, onSelect: () => command("queue_remove", { index }) }],
  ];
}

const filtersOpen = ref(false);
const hasFilters = computed(() => Object.values(player.value?.filters ?? {}).some(Boolean));

// The playlist open in the editor; editingShared is set for one shared with the server, which opens read-only.
const editing = ref<{ id: number; name: string } | null>(null);
const editingShared = ref(false);
const editorOpen = ref(false);
function editPlaylist(playlist: { id: number; name: string }, shared = false) {
  editing.value = playlist;
  editingShared.value = shared;
  editorOpen.value = true;
}
// The queue and the history share a card.
const list = ref("queue");
const lists = computed(() => [
  { label: "Queue", value: "queue", icon: "i-lucide-list-music", badge: player.value?.queue.length || undefined },
  { label: "History", value: "history", icon: "i-lucide-history" },
]);

// Several songs can be selected in each list, to queue, save or remove them together.
const queueSelection = useSelection(() => player.value?.queue ?? []);
const historySelection = useSelection(() => player.value?.history ?? []);

async function removeSelected() {
  // Everything selected is the same as clearing the queue, in one step.
  if (queueSelection.allSelected.value) {
    await command("queue_clear");
  } else {
    await command("queue_remove", { indices: queueSelection.selected.value });
  }
}

async function queueSelected(selection: Selection) {
  await play(selection.tracks.value);
  selection.clear();
}

// The user's own shared playlists are in their list already.
const { me } = useAuth();
const othersPlaylists = computed(() => (serverPlaylists.value ?? []).filter((playlist) => playlist.owner.id !== me.value?.user.id));
const songCount = (count: number) => `${count} ${count === 1 ? "song" : "songs"}`;
const canModerate = computed(() => guild.value.access === "moderator" || guild.value.access === "admin");

function playlistsChanged() {
  refreshNuxtData("library");
  loadServerPlaylists();
}

async function removeLiked(id: number) {
  if ((await playlists.run(() => $fetch(`/api/me/liked/${id}`, { method: "DELETE" }))) !== undefined) {
    await refreshNuxtData("library");
  }
}

</script>

<template>
  <div class="space-y-6">
    <div class="flex items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">Music player</h1>
      <UBadge v-if="error" color="warning" variant="subtle" icon="i-lucide-wifi-off" :label="error" />
      <UBadge v-else-if="connected" color="success" variant="subtle" icon="i-lucide-radio" label="Live" />
    </div>

    <div v-if="!view" class="space-y-4">
      <USkeleton class="h-40 w-full" />
      <USkeleton class="h-64 w-full" />
    </div>
    <template v-else>
      <UAlert
        v-if="!inVoice && !inBotChannel"
        color="neutral"
        variant="subtle"
        icon="i-lucide-headphones"
        title="Join KittyBot's voice channel"
        :description="`Join ${botChannelName ?? 'the voice channel KittyBot is in'}, then you can play and control the music from here.`"
      />
      <UAlert v-else-if="!inVoice" color="neutral" variant="subtle" icon="i-lucide-headphones" title="Join a voice channel" description="Join a voice channel in this server, then you can play music there from here." />
      <UAlert
        v-else-if="!inBotChannel"
        color="warning"
        variant="subtle"
        icon="i-lucide-triangle-alert"
        :title="track ? 'KittyBot is playing in another channel' : 'KittyBot is in another channel'"
        :description="`Join ${botChannelName ?? 'its voice channel'} to play and control the music.`"
      />
      <UAlert v-if="player?.waiting" color="warning" variant="subtle" icon="i-lucide-server-off" title="The music server is offline" description="The music goes on by itself as soon as there is one again." />

      <!-- On wide screens the player, DJ mode and search sit on the left, and the queue and history run beside them from
      top to bottom. Both fill the window below the header and the page's title, which take up 15.625rem, and their lists
      scroll, so neither side ends before the other. -->
      <div class="grid gap-6 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        <div class="flex min-w-0 flex-col gap-6 xl:min-h-[calc(100dvh-15.625rem)]">
          <UCard class="@container">
            <div v-if="track" class="flex flex-col gap-5 sm:flex-row">
              <img v-if="track.artwork_url" :src="track.artwork_url" alt="" class="size-40 shrink-0 self-center rounded-lg object-cover shadow-lg" referrerpolicy="no-referrer" />
              <div v-else class="flex size-40 shrink-0 items-center justify-center self-center rounded-lg bg-elevated">
                <UIcon name="i-lucide-disc-3" class="size-16 text-dimmed" />
              </div>
              <div class="flex min-w-0 flex-1 flex-col justify-between gap-3">
                <div class="min-w-0">
                  <p class="text-xs uppercase tracking-wide text-dimmed">
                    {{ player?.paused ? "Paused" : "Now playing" }}<template v-if="botChannelName ?? userChannelName"> in {{ botChannelName ?? userChannelName }}</template>
                  </p>
                  <a v-if="track.uri" :href="track.uri" target="_blank" rel="noopener" class="block truncate text-xl font-semibold hover:underline">{{ track.title }}</a>
                  <p v-else class="truncate text-xl font-semibold">{{ track.title }}</p>
                  <p class="flex min-w-0 items-center gap-2 text-muted">
                    <img v-if="track.artist_artwork_url" :src="track.artist_artwork_url" alt="" class="size-5 shrink-0 rounded-full object-cover" referrerpolicy="no-referrer" />
                    <span class="truncate">
                      <a v-if="track.artist_url" :href="track.artist_url" target="_blank" rel="noopener" class="hover:underline">{{ track.author }}</a>
                      <template v-else>{{ track.author }}</template>
                      <template v-if="requester(track)"> · added by {{ requester(track)!.name }}</template>
                    </span>
                  </p>
                  <p v-if="track.album_name" class="flex min-w-0 items-center gap-1.5 text-sm text-muted">
                    <UIcon name="i-lucide-disc-album" class="size-4 shrink-0" />
                    <a v-if="track.album_url" :href="track.album_url" target="_blank" rel="noopener" class="truncate hover:underline">{{ track.album_name }}</a>
                    <span v-else class="truncate">{{ track.album_name }}</span>
                  </p>
                  <div class="mt-2 flex flex-wrap items-center gap-2">
                    <UButton v-if="track.uri" :to="track.uri" target="_blank" size="xs" color="neutral" variant="subtle" :label="`Open on ${sourceName(track.source_name)}`" :style="sourceButtonStyle(track.source_name)">
                      <template #leading><SourceIcon :source="track.source_name" class="size-4" /></template>
                    </UButton>
                    <UBadge v-else color="neutral" variant="subtle" :label="sourceName(track.source_name)">
                      <template #leading><SourceIcon :source="track.source_name" class="size-3.5" /></template>
                    </UBadge>
                    <UTooltip v-if="track.isrc" text="International Standard Recording Code">
                      <UBadge color="neutral" variant="outline" :label="`ISRC ${track.isrc}`" class="font-mono" />
                    </UTooltip>
                  </div>
                </div>

                <div v-if="!track.is_stream" class="space-y-1">
                  <div class="relative">
                    <USlider
                      :model-value="shownPosition"
                      :min="0"
                      :max="track.length"
                      :step="1000"
                      :disabled="!inBotChannel || pending"
                      size="sm"
                      @update:model-value="(value) => (seeking = value ?? null)"
                      @change="seek(seeking ?? undefined)"
                    />
                    <!-- The parts SponsorBlock skips. -->
                    <span
                      v-for="(mark, i) in segmentMarks"
                      :key="`segment-${i}`"
                      class="pointer-events-none absolute top-1/2 h-1.5 min-w-0.5 -translate-y-1/2 rounded-full bg-warning"
                      :style="{ left: `${mark.left}%`, width: `${mark.width}%` }"
                    />
                    <!-- Gaps in the bar where chapters start. -->
                    <span
                      v-for="(mark, i) in chapterMarks"
                      :key="i"
                      class="pointer-events-none absolute top-1/2 h-2 w-0.5 -translate-x-1/2 -translate-y-1/2 bg-default"
                      :style="{ left: `${mark}%` }"
                    />
                  </div>
                  <div class="flex items-center justify-between gap-3 text-xs tabular-nums text-muted">
                    <span>{{ formatDuration(shownPosition) }}</span>
                    <div class="flex min-w-0 items-center gap-1">
                      <UDropdownMenu v-if="chapters.length" :items="chapterItems" :disabled="!inBotChannel || pending" :content="{ align: 'center' }" :ui="{ content: 'max-h-80' }">
                        <UButton
                          size="xs"
                          color="neutral"
                          variant="ghost"
                          icon="i-lucide-list"
                          class="min-w-0"
                          :label="currentChapter >= 0 ? `${currentChapter + 1}/${chapters.length} · ${chapters[currentChapter]!.name}` : `${chapters.length} chapters`"
                          :ui="{ label: 'truncate' }"
                        />
                      </UDropdownMenu>
                      <UTooltip v-else-if="player?.chapters_failed" text="This song may have chapters, but they couldn't be loaded">
                        <span class="flex min-w-0 items-center gap-1 text-dimmed">
                          <UIcon name="i-lucide-triangle-alert" class="size-3.5 shrink-0" />
                          <span class="truncate">Couldn't load the chapters</span>
                        </span>
                      </UTooltip>
                      <UPopover v-if="segments.length" :content="{ align: 'center' }">
                        <UButton size="xs" color="neutral" variant="ghost" class="shrink-0" :label="`Skips ${segments.length} ${segments.length === 1 ? 'part' : 'parts'}`">
                          <template #leading><span class="h-1.5 w-3 rounded-full bg-warning" /></template>
                        </UButton>
                        <template #content>
                          <div class="max-h-80 space-y-1.5 overflow-y-auto p-3 text-xs">
                            <p class="font-medium text-highlighted">Skipped by SponsorBlock</p>
                            <ul class="space-y-1 text-muted">
                              <li v-for="(segment, i) in segments" :key="i" class="flex justify-between gap-6">
                                <span>{{ segment.label }}</span>
                                <span class="tabular-nums">{{ formatDuration(segment.start) }}–{{ formatDuration(segment.end) }}</span>
                              </li>
                            </ul>
                          </div>
                        </template>
                      </UPopover>
                    </div>
                    <span>{{ formatDuration(track.length) }}</span>
                  </div>
                </div>

                <!-- Playback on top, the song's actions and the volume under it, so the volume never sits alone. -->
                <div class="flex flex-col gap-2">
                  <div class="flex flex-wrap items-center gap-1 sm:gap-2">
                    <UTooltip text="Previous">
                      <UButton icon="i-lucide-skip-back" color="neutral" variant="ghost" size="lg" aria-label="Previous" :disabled="!inBotChannel || pending" @click="command('previous')" />
                    </UTooltip>
                    <!-- The margin makes up for the larger size, so both rows line up. -->
                    <UButton
                      :icon="player?.paused ? 'i-lucide-play' : 'i-lucide-pause'"
                      size="xl"
                      class="-mx-0.5 rounded-full"
                      :aria-label="player?.paused ? 'Resume' : 'Pause'"
                      :disabled="!inBotChannel || pending"
                      @click="command(player?.paused ? 'resume' : 'pause')"
                    />
                    <UTooltip text="Next">
                      <UButton icon="i-lucide-skip-forward" color="neutral" variant="ghost" size="lg" aria-label="Next" :disabled="!inBotChannel || pending" @click="command('next')" />
                    </UTooltip>
                    <UTooltip text="Stop and leave">
                      <UButton icon="i-lucide-square" color="neutral" variant="ghost" size="lg" aria-label="Stop" :disabled="!inBotChannel || pending" @click="command('stop')" />
                    </UTooltip>
                    <UTooltip :text="queueType.label">
                      <UButton
                        :icon="queueType.icon"
                        :color="queueType.value === 'normal' ? 'neutral' : 'primary'"
                        variant="ghost"
                        size="lg"
                        :aria-label="queueType.label"
                        :disabled="!inBotChannel || pending"
                        @click="cycleQueueType"
                      />
                    </UTooltip>
                    <UTooltip :text="player?.autoplay ? 'Autoplay on: similar songs play when the queue runs out' : 'Autoplay off'">
                      <UButton
                        icon="i-lucide-infinity"
                        :color="player?.autoplay ? 'primary' : 'neutral'"
                        variant="ghost"
                        size="lg"
                        :aria-label="player?.autoplay ? 'Turn autoplay off' : 'Turn autoplay on'"
                        :aria-pressed="!!player?.autoplay"
                        :disabled="!inBotChannel || pending"
                        @click="toggleAutoplay"
                      />
                    </UTooltip>
                  </div>
                  <div class="flex flex-wrap items-center gap-1 sm:gap-2">
                    <UTooltip text="Like">
                      <UButton icon="i-lucide-heart" color="neutral" variant="ghost" size="lg" aria-label="Like" :disabled="pending" @click="command('like')" />
                    </UTooltip>
                    <UDropdownMenu :items="addToPlaylistItems" :content="{ align: 'start' }" @update:open="(open: boolean) => open && loadLibrary()">
                      <UTooltip text="Add to playlist">
                        <UButton icon="i-lucide-list-plus" color="neutral" variant="ghost" size="lg" aria-label="Add to playlist" :disabled="!track?.encoded || playlists.pending.value" />
                      </UTooltip>
                    </UDropdownMenu>
                    <UTooltip :text="lyricsOpen ? 'Hide lyrics' : 'Lyrics'">
                      <UButton
                        icon="i-lucide-mic-vocal"
                        :color="lyricsOpen ? 'primary' : 'neutral'"
                        variant="ghost"
                        size="lg"
                        aria-label="Lyrics"
                        :aria-pressed="lyricsOpen"
                        :disabled="!track"
                        @click="lyricsOpen = !lyricsOpen"
                      />
                    </UTooltip>
                    <UTooltip text="Filters">
                      <UButton
                        icon="i-lucide-sliders-horizontal"
                        :color="hasFilters ? 'primary' : 'neutral'"
                        variant="ghost"
                        size="lg"
                        aria-label="Filters"
                        @click="filtersOpen = true"
                      />
                    </UTooltip>
                    <div class="ml-auto flex min-w-36 max-w-56 flex-1 items-center gap-2">
                      <UIcon :name="shownVolume === 0 ? 'i-lucide-volume-x' : 'i-lucide-volume-2'" class="size-5 shrink-0 text-muted" />
                      <USlider
                        :model-value="shownVolume"
                        :min="0"
                        :max="200"
                        :step="5"
                        size="sm"
                        :disabled="!inBotChannel || pending"
                        @update:model-value="(value) => (volume = value ?? null)"
                        @change="setVolume(volume ?? undefined)"
                      />
                      <span class="w-9 text-right text-xs tabular-nums text-muted">{{ shownVolume }}%</span>
                    </div>
                  </div>
                </div>
              </div>
            </div>
            <template v-if="track && lyricsOpen">
              <USeparator class="my-5" />
              <LyricsPanel :track="track" :position="shownPosition" :can-seek="inBotChannel && !pending && !track.is_stream" @seek="(at) => command('seek', { position: at })" />
            </template>
            <div v-if="!track" class="flex flex-col items-center gap-2 py-8 text-center">
              <UIcon name="i-lucide-disc-3" class="size-12 text-dimmed" />
              <p class="font-medium">Nothing is playing</p>
              <p class="text-sm text-muted">Search for a song below, or paste a link, to start the music.</p>
            </div>
          </UCard>
          <UCard v-if="votes.length">
            <template #header>
              <h2 class="font-semibold">Votes</h2>
            </template>
            <ul class="space-y-2">
              <li v-for="vote in votes" :key="vote.id" class="flex items-center gap-3">
                <UAvatar :src="proposer(vote)?.avatar_url" :alt="proposer(vote)?.name ?? 'Someone'" size="sm" />
                <p class="min-w-0 flex-1 text-sm">
                  <span class="font-medium">{{ proposer(vote)?.name ?? "Someone" }}</span> wants to {{ vote.description }}
                  <span class="text-muted"> · {{ vote.votes ?? 0 }} of {{ vote.needed ?? 0 }} votes, until {{ clock(vote.expires_at) }}</span>
                </p>
                <UButton
                  size="xs"
                  color="success"
                  variant="subtle"
                  icon="i-lucide-thumbs-up"
                  :label="votedFor(vote) ? 'Voted' : 'Vote yes'"
                  :disabled="votedFor(vote) || !inBotChannel || pending"
                  @click="command('vote', { proposal: vote.id })"
                />
              </li>
            </ul>
            <p class="mt-3 text-xs text-muted">Everyone in the voice channel can vote. It passes once more than half of them voted for it.</p>
          </UCard>
          <UCard v-if="dj && (isDJ || dj.active || proposals.length)">
            <template #header>
              <div class="flex items-center justify-between gap-2">
                <h2 class="flex items-center gap-2 font-semibold">
                  DJ mode
                  <UBadge v-if="dj.active" color="primary" variant="subtle" size="sm" label="Active" />
                </h2>
                <USwitch v-if="isDJ" :model-value="dj.enabled" :disabled="pending" :label="dj.enabled ? 'On' : 'Off'" @update:model-value="(value: boolean) => command('dj_mode', { enabled: value })" />
              </div>
            </template>
            <p class="text-sm text-muted">{{ djStatus }}</p>
            <ul v-if="proposals.length" class="mt-3 space-y-2">
              <li v-for="proposal in proposals" :key="proposal.id" class="flex items-center gap-3">
                <UAvatar :src="proposer(proposal)?.avatar_url" :alt="proposer(proposal)?.name ?? 'Someone'" size="sm" />
                <p class="min-w-0 flex-1 text-sm">
                  <span class="font-medium">{{ proposer(proposal)?.name ?? "Someone" }}</span> wants to {{ proposal.description }}
                </p>
                <div v-if="isDJ" class="flex shrink-0 gap-1">
                  <UButton size="xs" color="success" variant="subtle" icon="i-lucide-check" label="Approve" :disabled="!inBotChannel || pending" @click="command('proposal_approve', { proposal: proposal.id })" />
                  <UButton size="xs" color="error" variant="subtle" icon="i-lucide-x" label="Deny" :disabled="!inBotChannel || pending" @click="command('proposal_deny', { proposal: proposal.id })" />
                  <UTooltip text="Deny and mute their requests for 30 minutes">
                    <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-volume-x" aria-label="Deny and mute their requests for 30 minutes" :disabled="!inBotChannel || pending" @click="command('proposal_mute', { proposal: proposal.id })" />
                  </UTooltip>
                </div>
              </li>
            </ul>
            <template v-if="isDJ && muted.length">
              <h3 class="mt-4 text-sm font-medium">Muted</h3>
              <ul class="mt-2 space-y-2">
                <li v-for="mute in muted" :key="mute.user_id" class="flex items-center gap-3">
                  <UAvatar :src="proposer(mute)?.avatar_url" :alt="proposer(mute)?.name ?? 'Someone'" size="sm" />
                  <p class="min-w-0 flex-1 truncate text-sm">
                    <span class="font-medium">{{ proposer(mute)?.name ?? "Someone" }}</span>
                    <span class="text-muted"> · until {{ clock(mute.until) }}</span>
                  </p>
                  <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-volume-2" label="Unmute" :disabled="pending" @click="command('unmute', { target: mute.user_id })" />
                </li>
              </ul>
            </template>
          </UCard>
          <div class="xl:relative xl:min-h-[30rem] xl:flex-1">
            <UCard class="xl:absolute xl:inset-0 xl:flex xl:flex-col" :ui="{ body: 'xl:flex xl:min-h-0 xl:flex-1 xl:flex-col' }">
              <UTabs v-model="tab" :items="tabs" variant="link" class="mb-4" />

              <div v-if="tab === 'search'" class="space-y-4 xl:flex xl:min-h-0 xl:flex-1 xl:flex-col">
                <form class="flex flex-col gap-2 sm:flex-row" @submit.prevent="search()">
                  <UInput v-model="query" icon="i-lucide-search" placeholder="Search for songs, albums or artists, or paste a link" class="flex-1" />
                  <USelect v-if="!isURL" v-model="source" :items="searchSources" class="sm:w-44" />
                  <UButton type="submit" :label="isURL ? 'Open' : 'Search'" :loading="searching" :disabled="!query.trim()" />
                </form>

                <div v-if="results" class="xl:flex xl:min-h-0 xl:flex-1 xl:flex-col">
                  <div v-if="results.playlist" class="mb-3 flex flex-wrap items-center justify-between gap-2">
                    <div class="flex min-w-0 items-center gap-2">
                      <p class="min-w-0 truncate font-medium">{{ results.playlist }} <span class="text-sm text-muted">({{ songCount(results.tracks.length) }})</span></p>
                    </div>
                    <div class="flex gap-2">
                      <UDropdownMenu :items="playlistMenu(results.tracks)" @update:open="(open: boolean) => open && loadLibrary()">
                        <UButton size="sm" color="neutral" variant="subtle" icon="i-lucide-list-music" label="Save to playlist" />
                      </UDropdownMenu>
                      <UButton size="sm" :icon="track ? 'i-lucide-list-plus' : 'i-lucide-play'" :label="track ? 'Add all' : 'Play all'" :disabled="!canPlay || pending" @click="playAll(results)" />
                    </div>
                  </div>
                  <SearchResults v-model:kind="kind" :results="results" :tree="tree" class="xl:flex xl:min-h-0 xl:flex-1 xl:flex-col" list-class="max-h-[28rem] xl:max-h-none xl:min-h-0 xl:flex-1">
                    <template #selected>
                      <UDropdownMenu :items="playlistMenu(tree.selectedTracks)" @update:open="(open: boolean) => open && loadLibrary()">
                        <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-list-music" label="Add to playlist" :disabled="tree.resolving.value" />
                      </UDropdownMenu>
                      <UButton size="xs" :icon="addIcon" :label="track ? 'Add to queue' : 'Play'" :loading="tree.resolving.value" :disabled="!canPlay || pending" @click="queueResults" />
                    </template>
                    <template #song="{ track: item }">
                      <UDropdownMenu :items="playlistMenu([item])" @update:open="(open: boolean) => open && loadLibrary()">
                        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-list-plus" aria-label="Add to playlist" />
                      </UDropdownMenu>
                      <UButton size="xs" :icon="addIcon" :aria-label="track ? 'Add to queue' : 'Play'" :disabled="!canPlay || pending" @click="play([item])" />
                    </template>
                    <template #collection="{ collection }">
                      <UDropdownMenu :items="playlistMenu(() => tree.load(collection))" @update:open="(open: boolean) => open && loadLibrary()">
                        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-list-plus" aria-label="Add all its songs to a playlist" />
                      </UDropdownMenu>
                      <UButton size="xs" :icon="addIcon" :aria-label="track ? 'Add all its songs to the queue' : 'Play all its songs'" :disabled="!canPlay || pending" @click="playQuery(collection.url)" />
                    </template>
                  </SearchResults>
                </div>
                <div v-else class="hidden flex-col items-center gap-2 py-12 text-center xl:flex">
                  <UIcon name="i-lucide-music" class="size-10 text-dimmed" />
                  <p class="text-sm text-muted">Songs, albums, artists and playlists you find show up here.</p>
                </div>
              </div>

              <div v-else class="xl:scroll-list xl:min-h-0 xl:flex-1">
                <div v-if="!library" class="space-y-2">
                  <USkeleton v-for="i in 4" :key="i" class="h-12 w-full" />
                </div>
                <div v-else class="grid grid-cols-1 gap-6 lg:grid-cols-2">
                  <div>
                    <div class="mb-2 flex items-center justify-between gap-2">
                      <h3 class="font-medium">Playlists</h3>
                      <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-plus" label="New playlist" @click="askPlaylistName('New playlist')" />
                    </div>
                    <p v-if="!library.playlists.length" class="text-sm text-muted">No playlists yet. Make one here, or save the queue as one.</p>
                    <ul class="space-y-2">
                      <li v-for="playlist in library.playlists" :key="playlist.id" class="flex items-center gap-3">
                        <div class="flex size-10 shrink-0 items-center justify-center rounded bg-elevated">
                          <UIcon name="i-lucide-list-music" class="size-5 text-dimmed" />
                        </div>
                        <div class="min-w-0 flex-1">
                          <button type="button" class="block max-w-full truncate text-left font-medium hover:underline" @click="editPlaylist(playlist)">{{ playlist.name }}</button>
                          <p class="text-sm text-muted">{{ songCount(playlist.tracks) }}</p>
                        </div>
                        <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-pencil" label="Edit" @click="editPlaylist(playlist)" />
                        <UButton size="xs" icon="i-lucide-play" label="Play" :disabled="!canPlay || pending || !playlist.tracks" @click="playFromLibrary(playlist.query)" />
                      </li>
                    </ul>
                    <template v-if="othersPlaylists.length">
                      <h3 class="mt-6 mb-2 font-medium">Shared in this server</h3>
                      <ul class="space-y-2">
                        <li v-for="playlist in othersPlaylists" :key="playlist.id" class="flex items-center gap-3">
                          <img v-if="playlist.owner.avatar_url" :src="playlist.owner.avatar_url" alt="" class="size-10 shrink-0 rounded" />
                          <div v-else class="flex size-10 shrink-0 items-center justify-center rounded bg-elevated">
                            <UIcon name="i-lucide-users" class="size-5 text-dimmed" />
                          </div>
                          <div class="min-w-0 flex-1">
                            <button type="button" class="block max-w-full truncate text-left font-medium hover:underline" @click="editPlaylist(playlist, true)">{{ playlist.name }}</button>
                            <p class="truncate text-sm text-muted">{{ songCount(playlist.tracks_count) }} · by {{ playlist.owner.name }}</p>
                          </div>
                          <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-eye" label="Open" @click="editPlaylist(playlist, true)" />
                          <UButton size="xs" icon="i-lucide-play" label="Play" :disabled="!canPlay || pending || !playlist.tracks_count" @click="playFromLibrary(playlist.query!)" />
                        </li>
                      </ul>
                    </template>
                    <h3 class="mt-6 mb-2 font-medium">Recently played</h3>
                    <p v-if="!library.played.length" class="text-sm text-muted">The last 10 songs you play in any server show up here.</p>
                    <ul class="space-y-2">
                      <li v-for="played in library.played" :key="played.id">
                        <TrackItem :track="played.track">
                          <UDropdownMenu :items="playlistMenu([played.track])">
                            <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-list-plus" aria-label="Add to playlist" :disabled="!played.track.encoded" />
                          </UDropdownMenu>
                          <UButton size="xs" :icon="addIcon" :label="track ? 'Add' : 'Play'" :disabled="!canPlay || pending" @click="playFromLibrary(played.query)" />
                        </TrackItem>
                      </li>
                    </ul>
                  </div>
                  <div>
                    <h3 class="mb-2 font-medium">Liked songs</h3>
                    <p v-if="!library.liked.length" class="text-sm text-muted">No liked songs yet. Like the playing song with the heart.</p>
                    <ul class="scroll-list max-h-[28rem] space-y-2 pr-1 xl:max-h-none">
                      <li v-for="liked in library.liked" :key="liked.id">
                        <TrackItem :track="liked.track">
                          <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-x" aria-label="Remove from liked songs" :disabled="playlists.pending.value" @click="removeLiked(liked.id)" />
                          <UButton size="xs" :icon="addIcon" :label="track ? 'Add' : 'Play'" :disabled="!canPlay || pending" @click="playFromLibrary(liked.query)" />
                        </TrackItem>
                      </li>
                    </ul>
                  </div>
                </div>
              </div>
            </UCard>
          </div>
        </div>
        <div class="relative min-w-0 xl:min-h-[40rem]">
          <UCard class="xl:absolute xl:inset-0 xl:flex xl:flex-col" :ui="{ body: 'xl:flex xl:min-h-0 xl:flex-1 xl:flex-col' }">
            <div class="mb-4 flex items-center justify-between gap-2 border-b border-default">
              <UTabs v-model="list" :items="lists" :content="false" variant="link" :ui="{ list: 'border-b-0' }" />
              <div v-if="list === 'queue' && player?.queue.length" class="flex gap-1">
                <UButton v-if="hasDuplicates" size="xs" color="neutral" variant="ghost" icon="i-lucide-copy-minus" label="Remove duplicates" :disabled="!inBotChannel || pending" @click="command('queue_dedupe')" />
                <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-shuffle" label="Shuffle" :disabled="!inBotChannel || pending" @click="command('queue_shuffle')" />
              </div>
              <UButton v-else-if="list === 'history' && player?.history.length" size="xs" color="neutral" variant="ghost" icon="i-lucide-trash-2" label="Clear" :disabled="!inBotChannel || pending" @click="command('history_clear')" />
            </div>
            <div v-if="list === 'queue'" class="xl:flex xl:min-h-0 xl:flex-1 xl:flex-col">
              <SelectionBar :selection="queueSelection">
                <UDropdownMenu :items="playlistMenu(queueSelection.tracks.value)" @update:open="(open: boolean) => open && loadLibrary()">
                  <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-list-music" label="Add to playlist" />
                </UDropdownMenu>
                <UButton size="xs" color="error" variant="subtle" icon="i-lucide-trash-2" label="Remove" :disabled="!inBotChannel || pending" @click="removeSelected" />
              </SelectionBar>
              <p v-if="!player?.queue.length" class="py-12 text-center text-sm text-muted">The queue is empty.</p>
              <ul v-else class="scroll-list @container max-h-[40rem] xl:max-h-none xl:min-h-0 xl:flex-1 space-y-1 pr-1">
                <li v-for="(item, index) in player.queue" :key="`${index}-${item.title}`">
                  <TrackItem :track="item" :index="index" :requester="requester(item)" selectable :selected="queueSelection.isSelected(index)" @select="queueSelection.toggle(index, $event)">
                    <div class="flex shrink-0">
                      <UTooltip text="Play now">
                        <UButton size="xs" color="primary" variant="ghost" icon="i-lucide-play" aria-label="Play now" :disabled="!inBotChannel || pending" @click="command('queue_jump', { index })" />
                      </UTooltip>
                      <!-- In a narrow list these are in a menu, so the title keeps its space. -->
                      <div class="hidden @lg:flex">
                        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-chevron-up" aria-label="Move up" :disabled="index === 0 || !inBotChannel || pending" @click="command('queue_move', { index, to: index - 1 })" />
                        <UButton
                          size="xs"
                          color="neutral"
                          variant="ghost"
                          icon="i-lucide-chevron-down"
                          aria-label="Move down"
                          :disabled="index === player.queue.length - 1 || !inBotChannel || pending"
                          @click="command('queue_move', { index, to: index + 1 })"
                        />
                        <UDropdownMenu :items="playlistMenu([item])" @update:open="(open: boolean) => open && loadLibrary()">
                          <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-list-plus" aria-label="Add to playlist" :disabled="!item.encoded" />
                        </UDropdownMenu>
                      </div>
                      <UDropdownMenu :items="queueItemMenu(item, index)" :content="{ align: 'end' }" @update:open="(open: boolean) => open && loadLibrary()">
                        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-ellipsis-vertical" aria-label="More actions" class="@lg:hidden" />
                      </UDropdownMenu>
                      <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-x" aria-label="Remove" class="hidden @lg:inline-flex" :disabled="!inBotChannel || pending" @click="command('queue_remove', { index })" />
                    </div>
                  </TrackItem>
                </li>
              </ul>
            </div>
            <div v-else class="xl:flex xl:min-h-0 xl:flex-1 xl:flex-col">
              <SelectionBar :selection="historySelection">
                <UDropdownMenu :items="playlistMenu(historySelection.tracks.value)" @update:open="(open: boolean) => open && loadLibrary()">
                  <UButton size="xs" color="neutral" variant="subtle" icon="i-lucide-list-music" label="Add to playlist" />
                </UDropdownMenu>
                <UButton size="xs" :icon="addIcon" :label="track ? 'Add to queue' : 'Play'" :disabled="!canPlay || pending" @click="queueSelected(historySelection)" />
              </SelectionBar>
              <p v-if="!player?.history.length" class="py-12 text-center text-sm text-muted">Nothing played yet.</p>
              <ul v-else class="scroll-list @container max-h-[40rem] xl:max-h-none xl:min-h-0 xl:flex-1 space-y-1 pr-1">
                <li v-for="(item, index) in player.history" :key="`${index}-${item.title}`">
                  <TrackItem :track="item" :requester="requester(item)" selectable :selected="historySelection.isSelected(index)" @select="historySelection.toggle(index, $event)">
                    <UButton v-if="item.uri" size="xs" color="neutral" variant="ghost" :icon="addIcon" aria-label="Play again" :disabled="!canPlay || pending" @click="playQuery(item.uri)" />
                  </TrackItem>
                </li>
              </ul>
            </div>
          </UCard>
        </div>
      </div>
    </template>
  </div>
  <UModal v-model:open="playlistDialog.open" :title="playlistDialog.title" :description="playlistDialog.tracks.length ? `${playlistDialog.tracks.length} ${playlistDialog.tracks.length === 1 ? 'song' : 'songs'} go into it.` : 'Add songs to it from the player.'">
    <template #body>
      <form class="flex gap-2" @submit.prevent="createPlaylist">
        <UInput v-model="playlistDialog.name" autofocus placeholder="Playlist name" :maxlength="100" class="flex-1" />
        <UButton type="submit" label="Create" :loading="playlists.pending.value" :disabled="!playlistDialog.name.trim()" />
      </form>
    </template>
  </UModal>
  <FilterEditor v-if="player" v-model:open="filtersOpen" :filters="player.filters ?? {}" :disabled="!inBotChannel || pending" @apply="(wanted) => command('filters', { filters: wanted })" />
  <PlaylistEditor
    v-model:open="editorOpen"
    :playlist="editing"
    :guild-id="editingShared ? guildID : undefined"
    :can-moderate="canModerate"
    :can-play="canPlay && !pending"
    @play="play"
    @changed="playlistsChanged"
  />
</template>
