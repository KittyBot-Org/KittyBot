<script setup lang="ts">
import type { GuildSummary, PlaylistDetails, PlaylistSong, SharedPlaylist, Track } from "~/utils/types";

// PlaylistEditor shows a playlist in a side panel.
// The user's own playlists can be renamed, reordered, shared and deleted, and every change is saved right away.
// A playlist someone shared with the server (guildId set) is read-only: it plays, and the user can save a copy. Its
// owner and the server's moderators can take it out of the server.
const props = defineProps<{ playlist: { id: number; name: string } | null; canPlay: boolean; guildId?: string; canModerate?: boolean }>();
const emit = defineEmits<{ play: [tracks: Track[]]; changed: [] }>();
const open = defineModel<boolean>("open", { default: false });

const { me } = useAuth();
const toast = useToast();
const { run, pending } = useApiAction();
const songs = ref<PlaylistSong[]>([]);
const loading = ref(false);
const name = ref("");
const confirmDelete = ref(false);
const shareCode = ref("");
const sharedGuilds = ref<string[]>([]);
const owner = ref<SharedPlaylist["owner"] | null>(null);

const shared = computed(() => !!props.guildId);
const mine = computed(() => !shared.value || owner.value?.id === me.value?.user.id);
const base = computed(() => (props.playlist ? `/api/me/playlists/${props.playlist.id}` : ""));
const shareURL = computed(() => (shareCode.value ? `${window.location.origin}/playlists/shared/${shareCode.value}` : ""));

async function load() {
  if (!props.playlist) return;
  loading.value = true;
  if (shared.value) {
    const result = await run(() => $fetch<SharedPlaylist>(`/api/guilds/${props.guildId}/playlists/${props.playlist!.id}`));
    if (result) {
      songs.value = result.tracks ?? [];
      name.value = result.name;
      owner.value = result.owner;
    }
  } else {
    const result = await run(() => $fetch<PlaylistDetails>(`${base.value}/tracks`));
    if (result) {
      songs.value = result.tracks;
      name.value = result.name;
      shareCode.value = result.share_code;
      sharedGuilds.value = result.guilds;
    }
  }
  loading.value = false;
}

watch(
  () => [open.value, props.playlist?.id, props.guildId],
  () => {
    if (open.value && props.playlist) {
      confirmDelete.value = false;
      clearSearch();
      songs.value = [];
      shareCode.value = "";
      sharedGuilds.value = [];
      owner.value = null;
      name.value = props.playlist.name;
      load();
    }
  },
  { immediate: true },
);

async function rename() {
  const value = name.value.trim();
  if (!value || value === props.playlist?.name) return;
  if ((await run(() => $fetch(base.value, { method: "PATCH", body: { name: value } }), `Renamed to ${value}`)) !== undefined) {
    emit("changed");
  }
}

// move shows the new order right away and loads the saved one back if saving fails.
async function move(index: number, to: number) {
  const song = songs.value[index];
  if (!song || to < 0 || to >= songs.value.length) return;
  songs.value.splice(index, 1);
  songs.value.splice(to, 0, song);
  if ((await run(() => $fetch(`${base.value}/tracks/${song.id}`, { method: "PATCH", body: { to } }))) === undefined) {
    await load();
  }
}

async function remove(song: PlaylistSong) {
  if ((await run(() => $fetch(`${base.value}/tracks/${song.id}`, { method: "DELETE" }), `Removed ${song.track.title}`)) !== undefined) {
    songs.value = songs.value.filter((item) => item.id !== song.id);
    emit("changed");
  }
}

// Several songs can be selected, to play or remove them together.
const selection = useSelection(() => songs.value.map((song) => song.track));

async function removeSelected() {
  const chosen = selection.selected.value.map((index) => songs.value[index]).filter((song): song is PlaylistSong => !!song);
  const removed = new Set<number>();
  await run(async () => {
    for (const song of chosen) {
      await $fetch(`${base.value}/tracks/${song.id}`, { method: "DELETE" });
      removed.add(song.id);
    }
    return true;
  }, `Removed ${chosen.length === 1 ? chosen[0]!.track.title : `${chosen.length} songs`}`);
  // Songs removed before a failure are gone too.
  if (removed.size) {
    songs.value = songs.value.filter((song) => !removed.has(song.id));
    emit("changed");
  }
}

// Songs are found and added here without playing them.
const { query, source, results, previous, kind, searching, isURL, search, open: openCollection, back, clear: clearSearch } = useSongSearch();
const resultSelection = useSelection(() => results.value?.tracks ?? []);

async function addSongs(tracks: Track[]) {
  const chosen = tracks.filter((track) => track.encoded);
  if (!chosen.length) return;
  const what = chosen.length === 1 ? chosen[0]!.title : `${chosen.length} songs`;
  await run(async () => {
    // The server takes 500 songs at a time, and links can have more.
    for (let i = 0; i < chosen.length; i += 500) {
      await $fetch(`${base.value}/tracks`, { method: "POST", body: { tracks: chosen.slice(i, i + 500) } });
    }
  }, `Added ${what}`);
  resultSelection.clear();
  // Load the list again either way: some songs may be in before a failure, and the new ones need their ids.
  await load();
  emit("changed");
}

function playSelected() {
  emit("play", selection.tracks.value);
  selection.clear();
}

async function deletePlaylist() {
  if ((await run(() => $fetch(base.value, { method: "DELETE" }), `Deleted ${props.playlist?.name}`)) !== undefined) {
    open.value = false;
    emit("changed");
  }
}

// Sharing by link.
async function createLink() {
  const result = await run(() => $fetch<{ share_code: string }>(`${base.value}/link`, { method: "PUT" }));
  if (result) {
    shareCode.value = result.share_code;
    await copyLink();
  }
}

async function copyLink() {
  await navigator.clipboard.writeText(shareURL.value);
  toast.add({ title: "Copied the link", description: "Anyone with it can see the songs and save a copy.", color: "success", icon: "i-lucide-link" });
}

async function stopLink() {
  if ((await run(() => $fetch(`${base.value}/link`, { method: "DELETE" }), "The old link doesn't work any more")) !== undefined) {
    shareCode.value = "";
  }
}

// Sharing with servers: the servers KittyBot is in with the user, loaded when the panel opens on an own playlist.
const { data: guilds, execute: loadGuilds } = useFetch<GuildSummary[]>("/api/guilds", { lazy: true, server: false, immediate: false, key: "guilds" });
const botGuilds = computed(() => (guilds.value ?? []).filter((guild) => guild.joined));
watch(
  () => open.value && !shared.value,
  (ownOpen) => ownOpen && !guilds.value && loadGuilds(),
  { immediate: true },
);

async function setGuildShared(guild: GuildSummary, value: boolean) {
  const url = `/api/guilds/${guild.id}/playlists/${props.playlist!.id}`;
  const done = await run(
    () => $fetch(url, { method: value ? "PUT" : "DELETE" }),
    value ? `Shared with ${guild.name}` : `Taken out of ${guild.name}`,
  );
  if (done !== undefined) {
    sharedGuilds.value = value ? [...sharedGuilds.value, guild.id] : sharedGuilds.value.filter((id) => id !== guild.id);
  }
}

// For playlists shared with the server.
async function saveCopy() {
  const tracks = songs.value.map((song) => song.track).filter((track) => track.encoded);
  const copied = await run(
    () => $fetch("/api/me/playlists", { method: "POST", body: { name: name.value, tracks } }),
    `Saved ${name.value} to your playlists`,
  );
  if (copied) emit("changed");
}

async function takeOut() {
  const done = await run(() => $fetch(`/api/guilds/${props.guildId}/playlists/${props.playlist!.id}`, { method: "DELETE" }), `Took ${name.value} out of the server`);
  if (done !== undefined) {
    open.value = false;
    emit("changed");
  }
}
</script>

<template>
  <USlideover v-model:open="open" :title="name || playlist?.name || 'Playlist'" :description="`${songs.length} ${songs.length === 1 ? 'song' : 'songs'}${owner ? ` · by ${owner.name}` : ''}`" :ui="{ content: 'max-w-xl' }">
    <template #body>
      <div class="space-y-5">
        <form v-if="!shared" class="flex gap-2" @submit.prevent="rename">
          <UInput v-model="name" :maxlength="100" placeholder="Playlist name" class="flex-1" />
          <UButton type="submit" color="neutral" variant="subtle" label="Rename" :disabled="pending || !name.trim() || name.trim() === playlist?.name" />
        </form>

        <div class="flex flex-wrap gap-2">
          <UButton icon="i-lucide-play" label="Play all" :disabled="!canPlay || !songs.length" @click="emit('play', songs.map((song) => song.track))" />
          <template v-if="shared">
            <UButton v-if="!mine" icon="i-lucide-copy-plus" color="neutral" variant="subtle" label="Save a copy" :disabled="pending || !songs.length" @click="saveCopy" />
            <UButton v-if="mine || canModerate" icon="i-lucide-circle-minus" color="error" variant="subtle" label="Take out of the server" :disabled="pending" @click="takeOut" />
          </template>
          <template v-else>
            <UButton v-if="!confirmDelete" icon="i-lucide-trash-2" color="error" variant="subtle" label="Delete playlist" @click="confirmDelete = true" />
            <template v-else>
              <UButton icon="i-lucide-trash-2" color="error" label="Yes, delete it" :loading="pending" @click="deletePlaylist" />
              <UButton color="neutral" variant="subtle" label="Cancel" @click="confirmDelete = false" />
            </template>
          </template>
        </div>

        <div v-if="!shared" class="space-y-3 rounded-lg border border-default p-4">
          <h3 class="flex items-center gap-2 font-medium"><UIcon name="i-lucide-list-plus" class="size-4" /> Add songs</h3>
          <form class="flex flex-col gap-2 sm:flex-row" @submit.prevent="search()">
            <UInput v-model="query" icon="i-lucide-search" placeholder="Search, or paste a link" class="flex-1" />
            <USelect v-if="!isURL" v-model="source" :items="searchSources" class="sm:w-36" />
            <UButton type="submit" color="neutral" variant="subtle" :label="isURL ? 'Show songs' : 'Search'" :loading="searching" :disabled="!query.trim()" />
          </form>
          <div v-if="results">
            <SearchCollections v-model:kind="kind" :results="results" :loading="searching" class="max-h-80 overflow-y-auto" @open="openCollection" />
            <div class="mb-2 flex items-center justify-between gap-2">
              <UButton v-if="previous" size="xs" color="neutral" variant="ghost" icon="i-lucide-arrow-left" aria-label="Back to the results" @click="back" />
              <p class="min-w-0 flex-1 truncate text-sm text-muted">{{ results.playlist || "Results" }} · {{ results.tracks.length }} {{ results.tracks.length === 1 ? "song" : "songs" }}</p>
              <div class="flex shrink-0 gap-1">
                <UButton v-if="results.playlist" size="xs" icon="i-lucide-plus" label="Add all" :disabled="pending" @click="addSongs(results.tracks)" />
                <UButton size="xs" color="neutral" variant="ghost" label="Close" @click="clearSearch" />
              </div>
            </div>
            <SelectionBar v-if="kind === 'song' || !results.collections?.length" :selection="resultSelection">
              <UButton size="xs" icon="i-lucide-plus" label="Add" :disabled="pending" @click="addSongs(resultSelection.tracks.value)" />
            </SelectionBar>
            <ul v-if="kind === 'song' || !results.collections?.length" class="max-h-72 space-y-1 overflow-y-auto pr-1">
              <li v-for="(item, index) in results.tracks" :key="`${index}-${item.encoded}`">
                <TrackItem :track="item" selectable :selected="resultSelection.isSelected(index)" @select="resultSelection.toggle(index, $event)">
                  <UButton size="xs" icon="i-lucide-plus" :aria-label="`Add ${item.title}`" :disabled="pending" @click="addSongs([item])" />
                </TrackItem>
              </li>
            </ul>
          </div>
        </div>

        <div v-if="!shared" class="space-y-4 rounded-lg border border-default p-4">
          <h3 class="flex items-center gap-2 font-medium"><UIcon name="i-lucide-share-2" class="size-4" /> Sharing</h3>
          <div class="space-y-2">
            <p class="text-sm text-muted">Anyone with the link can see the songs and save a copy.</p>
            <div v-if="shareCode" class="flex gap-2">
              <UInput :model-value="shareURL" readonly class="flex-1" @focus="($event.target as HTMLInputElement).select()" />
              <UTooltip text="Copy the link">
                <UButton icon="i-lucide-copy" color="neutral" variant="subtle" aria-label="Copy the link" @click="copyLink" />
              </UTooltip>
              <UTooltip text="Stop sharing the link">
                <UButton icon="i-lucide-link-2-off" color="error" variant="subtle" aria-label="Stop sharing the link" :disabled="pending" @click="stopLink" />
              </UTooltip>
            </div>
            <UButton v-else icon="i-lucide-link" color="neutral" variant="subtle" label="Create a link" :disabled="pending" @click="createLink" />
          </div>
          <div class="space-y-2">
            <p class="text-sm text-muted">Everyone in these servers can play it, on the website or with <code>/playlists play</code>.</p>
            <p v-if="!botGuilds.length" class="text-sm text-dimmed">KittyBot isn't in any of your servers.</p>
            <ul v-else class="max-h-56 space-y-2 overflow-y-auto pr-1">
              <li v-for="guild in botGuilds" :key="guild.id" class="flex items-center justify-between gap-2">
                <span class="flex min-w-0 items-center gap-2">
                  <GuildIcon :name="guild.name" :icon-url="guild.icon_url" size="sm" />
                  <span class="truncate text-sm">{{ guild.name }}</span>
                </span>
                <USwitch :model-value="sharedGuilds.includes(guild.id)" :disabled="pending" :aria-label="`Share with ${guild.name}`" @update:model-value="(value: boolean) => setGuildShared(guild, value)" />
              </li>
            </ul>
          </div>
        </div>

        <div v-if="loading" class="space-y-2">
          <USkeleton v-for="i in 5" :key="i" class="h-12" />
        </div>
        <p v-else-if="!songs.length" class="text-sm text-muted">No songs yet.<template v-if="!shared"> Add some above, or with the playlist button on songs in the player.</template></p>
        <SelectionBar :selection="selection">
          <UButton size="xs" icon="i-lucide-play" label="Play" :disabled="!canPlay" @click="playSelected" />
          <UButton v-if="!shared" size="xs" color="error" variant="subtle" icon="i-lucide-trash-2" label="Remove" :disabled="pending" @click="removeSelected" />
        </SelectionBar>
        <ul v-if="!loading && songs.length" class="space-y-1">
          <li v-for="(song, index) in songs" :key="song.id">
            <TrackItem :track="song.track" :index="index" selectable :selected="selection.isSelected(index)" @select="selection.toggle(index, $event)">
              <div class="flex shrink-0">
                <UTooltip text="Play">
                  <UButton size="xs" color="primary" variant="ghost" icon="i-lucide-play" aria-label="Play" :disabled="!canPlay || !song.track.encoded" @click="emit('play', [song.track])" />
                </UTooltip>
                <template v-if="!shared">
                  <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-chevron-up" aria-label="Move up" :disabled="index === 0 || pending" @click="move(index, index - 1)" />
                  <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-chevron-down" aria-label="Move down" :disabled="index === songs.length - 1 || pending" @click="move(index, index + 1)" />
                  <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-x" aria-label="Remove" :disabled="pending" @click="remove(song)" />
                </template>
              </div>
            </TrackItem>
          </li>
        </ul>
      </div>
    </template>
  </USlideover>
</template>
