<script setup lang="ts">
import type { SharedPlaylist, VoiceGuild } from "~/utils/types";

// A playlist someone shared by link. Anyone can look at it; logged in, people can save a copy or play it where they
// are in a voice channel with KittyBot.
const route = useRoute();
const { me, login } = useAuth();
const { run, pending } = useApiAction();

const { data: playlist, status, error } = useFetch<SharedPlaylist>(() => `/api/shared/playlists/${route.params.code}`, { lazy: true, server: false });
useHead({ title: () => (playlist.value ? `${playlist.value.name} · KittyBot` : "Shared playlist · KittyBot") });

const tracks = computed(() => (playlist.value?.tracks ?? []).map((song) => song.track).filter((track) => track.encoded));
const mine = computed(() => !!me.value && playlist.value?.owner.id === me.value.user.id);

// The servers the user is in a voice channel in, to play the playlist there. Only asked when logged in.
const { data: allVoiceGuilds, execute: loadVoice } = useFetch<VoiceGuild[]>("/api/me/voice", { lazy: true, server: false, immediate: false, default: () => [] });
const voiceGuilds = computed(() => allVoiceGuilds.value.filter((guild) => guild.joined));
watch(me, (value) => value && loadVoice(), { immediate: true });

async function saveCopy() {
  if (!playlist.value) return;
  const name = playlist.value.name;
  await run(() => $fetch("/api/me/playlists", { method: "POST", body: { name, tracks: tracks.value } }), `Saved ${name} to your playlists`);
}

// Playing sends the songs themselves, since the playlist isn't the user's and may not be shared with the server.
async function playIn(guild: VoiceGuild) {
  await run(
    () => $fetch(`/api/guilds/${guild.id}/player/play`, { method: "POST", body: { encoded: tracks.value.slice(0, 100).map((track) => track.encoded) } }),
    `Playing ${playlist.value?.name} in ${guild.channel}`,
  );
}
</script>

<template>
  <UContainer class="py-10">
    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-link-2-off" :title="errorMessage(error)" description="Ask whoever sent it for a new link." />
    <div v-else-if="status === 'pending' || !playlist" class="space-y-3">
      <USkeleton class="h-10 w-72" />
      <USkeleton v-for="i in 6" :key="i" class="h-12" />
    </div>
    <template v-else>
      <div class="mb-6 flex flex-wrap items-end justify-between gap-4">
        <div class="flex items-center gap-4">
          <div class="flex size-20 shrink-0 items-center justify-center rounded-lg bg-elevated">
            <UIcon name="i-lucide-list-music" class="size-10 text-primary" />
          </div>
          <div class="min-w-0">
            <p class="text-xs uppercase tracking-wide text-dimmed">Shared playlist</p>
            <h1 class="truncate text-3xl font-semibold">{{ playlist.name }}</h1>
            <p class="flex items-center gap-2 text-muted">
              <UAvatar :src="playlist.owner.avatar_url" :alt="playlist.owner.name" size="2xs" />
              by {{ playlist.owner.name }} · {{ playlist.tracks_count }} {{ playlist.tracks_count === 1 ? "song" : "songs" }}
            </p>
          </div>
        </div>
        <div class="flex flex-wrap gap-2">
          <template v-if="me">
            <UButton v-for="guild in voiceGuilds" :key="guild.id" icon="i-lucide-play" :label="`Play in ${guild.channel}`" :disabled="pending || !tracks.length" @click="playIn(guild)" />
            <UButton v-if="!mine" icon="i-lucide-copy-plus" color="neutral" variant="subtle" label="Save to my playlists" :disabled="pending || !tracks.length" @click="saveCopy" />
          </template>
          <UButton v-else icon="i-simple-icons-discord" label="Log in to play or save it" @click="login()" />
        </div>
      </div>
      <p v-if="me && !voiceGuilds.length" class="mb-4 text-sm text-muted">Join a voice channel in a server with KittyBot to play it there.</p>

      <UCard>
        <p v-if="!playlist.tracks?.length" class="text-sm text-muted">This playlist has no songs yet.</p>
        <ul v-else class="space-y-2">
          <li v-for="(song, index) in playlist.tracks" :key="song.id">
            <TrackItem :track="song.track" :index="index" />
          </li>
        </ul>
      </UCard>
    </template>
  </UContainer>
</template>
