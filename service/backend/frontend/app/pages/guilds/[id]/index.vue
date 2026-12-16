<script setup lang="ts">
import type { GuildOverview, PlayerView } from "~/utils/types";

// The start page of a guild's dashboard: a few numbers, what's playing, and what may need a look.
const guild = useGuild();
const base = computed(() => `/guilds/${guild.value.id}`);
const isModerator = computed(() => accessAtLeast(guild.value.access, "moderator"));
const isAdmin = computed(() => accessAtLeast(guild.value.access, "admin"));

const { data: overview, error } = useFetch<GuildOverview>(() => `/api/guilds/${guild.value.id}/overview`, { lazy: true, server: false });
const { data: playerView } = useFetch<PlayerView>(() => `/api/guilds/${guild.value.id}/player`, { lazy: true, server: false });
const player = computed(() => (playerView.value?.player?.active ? playerView.value.player : null));

const stats = computed(() => {
  const o = overview.value;
  if (!o) return [];
  return [
    { label: "Members", value: o.member_count.toLocaleString(), icon: "i-lucide-users" },
    { label: "Boosts", value: o.boost_tier ? `${o.boosts} · level ${o.boost_tier}` : String(o.boosts), icon: "i-lucide-gem" },
    { label: "Tags", value: o.published_tags ? `${o.tags} · ${o.published_tags} published` : String(o.tags), icon: "i-lucide-tags" },
    { label: "KittyBot joined", value: formatDay(o.joined_at), icon: "i-lucide-cat" },
    { label: "Server created", value: formatDay(o.created_at), icon: "i-lucide-cake" },
  ];
});

type Notice = { title: string; description: string; color: "warning" | "error" | "info"; icon: string; to: string; action: string };

// Things that likely need someone's attention, most pressing first.
const notices = computed<Notice[]>(() => {
  const o = overview.value;
  if (!o) return [];
  const list: Notice[] = [];
  if (o.reports?.open) {
    list.push({ title: `${o.reports.open} open ${o.reports.open === 1 ? "report" : "reports"}`, description: "Members reported something no moderator looked at yet.", color: "warning", icon: "i-lucide-flag", to: `${base.value}/moderation`, action: "Review" });
  }
  if (o.setup && (o.setup.join_messages || o.setup.leave_messages) && !o.setup.announcement_channel) {
    list.push({ title: "Join and leave messages go nowhere", description: "They are on, but no announcement channel is set to post them in.", color: "error", icon: "i-lucide-megaphone-off", to: `${base.value}/settings`, action: "Pick a channel" });
  }
  if (o.reports && !o.reports.enabled) {
    list.push({ title: "Reports are off", description: "Members can't report messages or users until a moderation log channel is set.", color: "info", icon: "i-lucide-shield-off", to: `${base.value}/moderation`, action: "Turn on" });
  }
  if (o.setup && !o.setup.dj_role) {
    list.push({ title: "Everyone controls the music", description: "Without a DJ role, anyone in the voice channel can skip, stop and change the queue.", color: "info", icon: "i-lucide-disc-3", to: `${base.value}/settings`, action: "Set a DJ role" });
  }
  return list;
});

function formatDay(value: string): string {
  return new Date(value).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
}
</script>

<template>
  <div class="space-y-6">
    <div>
      <h1 class="text-2xl font-semibold">Overview</h1>
      <p class="text-muted">How {{ guild.name }} is doing with KittyBot.</p>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />

    <div class="grid grid-cols-[repeat(auto-fit,minmax(9rem,1fr))] gap-3">
      <template v-if="overview">
        <UCard v-for="stat in stats" :key="stat.label" variant="subtle">
          <div class="flex items-center gap-2 text-sm text-muted"><UIcon :name="stat.icon" class="size-4 text-primary" />{{ stat.label }}</div>
          <p class="mt-1 text-lg font-semibold">{{ stat.value }}</p>
        </UCard>
      </template>
      <template v-else>
        <USkeleton v-for="i in 5" :key="i" class="h-20" />
      </template>
    </div>

    <div v-if="notices.length" class="space-y-2">
      <UAlert
        v-for="notice in notices"
        :key="notice.title"
        :color="notice.color"
        variant="subtle"
        :icon="notice.icon"
        :title="notice.title"
        :description="notice.description"
        :actions="[{ label: notice.action, to: notice.to, color: notice.color, variant: 'outline' }]"
        orientation="horizontal"
      />
    </div>
    <UAlert v-else-if="overview && isModerator" color="success" variant="subtle" icon="i-lucide-circle-check" title="All good" description="Nothing needs a look right now." />

    <div class="grid grid-cols-1 gap-3 md:grid-cols-2">
      <UCard>
        <template #header><h2 class="flex items-center gap-2 font-semibold"><UIcon name="i-lucide-disc-3" class="size-5 text-primary" />Music</h2></template>
        <div v-if="player?.track" class="flex items-center gap-3">
          <img v-if="player.track.artwork_url" :src="player.track.artwork_url" alt="" class="size-14 rounded-md object-cover" />
          <div class="min-w-0 flex-1">
            <p class="truncate font-medium">{{ player.track.title }}</p>
            <p class="truncate text-sm text-muted">{{ player.track.author }} · {{ player.paused ? "paused" : "playing" }} · {{ player.queue.length }} queued</p>
          </div>
        </div>
        <p v-else class="text-muted">Nothing is playing right now.</p>
        <template #footer><UButton :to="`/player/${guild.id}`" label="Open the player" icon="i-lucide-play" variant="subtle" /></template>
      </UCard>

      <UCard v-if="overview?.reports">
        <template #header><h2 class="flex items-center gap-2 font-semibold"><UIcon name="i-lucide-shield" class="size-5 text-primary" />Moderation</h2></template>
        <p class="text-3xl font-semibold">{{ overview.reports.open }} <span class="text-base font-normal text-muted">open of {{ overview.reports.total }} reports</span></p>
        <p class="text-sm text-muted">{{ overview.reports.enabled ? "Reports are on." : "Reports are off." }}</p>
        <template #footer><UButton :to="`${base}/moderation`" label="Moderation" icon="i-lucide-shield" variant="subtle" /></template>
      </UCard>

      <UCard v-if="overview?.setup">
        <template #header><h2 class="flex items-center gap-2 font-semibold"><UIcon name="i-lucide-settings" class="size-5 text-primary" />Setup</h2></template>
        <ul class="space-y-1 text-sm">
          <li v-for="item in [
            { label: 'Join messages', on: overview.setup.join_messages },
            { label: 'Leave messages', on: overview.setup.leave_messages },
            { label: 'Announcement channel', on: overview.setup.announcement_channel },
            { label: 'DJ role', on: overview.setup.dj_role },
            { label: 'Role saver', on: overview.setup.role_saver },
          ]" :key="item.label" class="flex items-center justify-between">
            <span>{{ item.label }}</span>
            <UBadge :color="item.on ? 'success' : 'neutral'" variant="subtle" :label="item.on ? 'On' : 'Off'" />
          </li>
        </ul>
        <template #footer><UButton :to="`${base}/settings`" label="Settings" icon="i-lucide-settings" variant="subtle" /></template>
      </UCard>

      <UCard v-if="isAdmin">
        <template #header><h2 class="flex items-center gap-2 font-semibold"><UIcon name="i-lucide-tags" class="size-5 text-primary" />Tags</h2></template>
        <p class="text-3xl font-semibold">{{ overview?.tags ?? "…" }} <span class="text-base font-normal text-muted">tags, {{ overview?.published_tags ?? 0 }} as their own command</span></p>
        <template #footer><UButton :to="`${base}/tags`" label="Tags" icon="i-lucide-tags" variant="subtle" /></template>
      </UCard>
    </div>
  </div>
</template>
