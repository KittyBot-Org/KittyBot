<script setup lang="ts">
import type { DevGuilds, Shard } from "~/utils/types";

definePageMeta({ middleware: "auth" });
useHead({ title: "Dev · KittyBot" });

const { data, status, error, refresh } = useFetch<DevGuilds>("/api/dev/guilds", { lazy: true, server: false });
const { data: shards } = useFetch<Shard[]>("/api/shards", { lazy: true, server: false, default: () => [] });

// The shard matrix colors each shard by its state, so a disconnected one stands out among hundreds.
type ShardState = "ready" | "starting" | "down";
const shardStates: { key: ShardState; label: string; class: string }[] = [
  { key: "ready", label: "Ready", class: "bg-success/20 text-success" },
  { key: "starting", label: "Connecting", class: "bg-warning/20 text-warning" },
  { key: "down", label: "Down", class: "bg-error/20 text-error" },
];
function shardState(shard: Shard): ShardState {
  const status = shard.status.toLowerCase();
  if (status === "ready") return "ready";
  if (/(connect|identif|resum|wait|start)/.test(status) && !status.includes("disconnect")) return "starting";
  return "down";
}
const shardCounts = computed(() => {
  const counts: Partial<Record<ShardState, number>> = {};
  for (const shard of shards.value ?? []) counts[shardState(shard)] = (counts[shardState(shard)] ?? 0) + 1;
  return counts;
});
</script>

<template>
  <UContainer class="space-y-6 py-10">
    <div class="flex items-center justify-between">
      <h1 class="text-3xl font-semibold">Dev</h1>
      <UButton icon="i-lucide-refresh-cw" color="neutral" variant="ghost" label="Refresh" :loading="status === 'pending'" @click="refresh()" />
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <template v-else-if="data">
      <div class="grid grid-cols-2 gap-4 sm:grid-cols-4">
        <UCard variant="subtle"><p class="text-sm text-muted">Servers</p><p class="text-2xl font-semibold">{{ data.total_guilds.toLocaleString() }}</p></UCard>
        <UCard variant="subtle"><p class="text-sm text-muted">Playing</p><p class="text-2xl font-semibold">{{ data.players }}</p></UCard>
        <UCard variant="subtle"><p class="text-sm text-muted">Bot version</p><p class="truncate text-2xl font-semibold">{{ data.version || "?" }}</p><p class="truncate text-xs text-dimmed">{{ data.commit }}</p></UCard>
        <UCard variant="subtle"><p class="text-sm text-muted">Bot started</p><p class="text-lg font-semibold">{{ data.started ? formatDate(data.started) : "?" }}</p></UCard>
      </div>

      <UCard>
        <template #header>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h2 class="font-semibold">Shards</h2>
            <div class="flex flex-wrap gap-3 text-sm text-muted">
              <span v-for="state in shardStates" :key="state.key" class="flex items-center gap-1.5">
                <span class="size-2.5 rounded-sm" :class="state.class" /> {{ state.label }} {{ shardCounts[state.key] ?? 0 }}
              </span>
            </div>
          </div>
        </template>
        <p v-if="!shards.length" class="text-muted">No shards reported.</p>
        <div v-else class="grid grid-cols-[repeat(auto-fill,minmax(3rem,1fr))] gap-1.5">
          <UTooltip v-for="shard in shards" :key="shard.id" :text="`${shard.status} · ${shard.ping}ms · ${shard.guilds} servers`">
            <div class="flex aspect-square flex-col items-center justify-center rounded-md text-xs font-medium tabular-nums" :class="shardStates.find((s) => s.key === shardState(shard))?.class">
              <span>{{ shard.id }}</span>
              <span class="text-[10px] opacity-75">{{ shard.ping }}ms</span>
            </div>
          </UTooltip>
        </div>
      </UCard>

      <UCard>
        <template #header><h2 class="font-semibold">Players</h2></template>
        <p v-if="!data.guilds.length" class="text-sm text-muted">No players right now.</p>
        <div v-else class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <NuxtLink
            v-for="guild in data.guilds"
            :key="guild.id"
            :to="`/player/${guild.id}`"
            class="flex items-center gap-3 rounded-lg border border-default p-3 transition-colors hover:bg-elevated/50"
          >
            <GuildIcon :name="guild.name" :icon-url="guild.icon_url" size="lg" />
            <div class="min-w-0 flex-1">
              <p class="truncate font-medium">{{ guild.name }}</p>
              <p class="text-sm text-muted">{{ guild.members }} members · {{ guild.queue_size }} queued · {{ guild.history_size }} played</p>
            </div>
            <UBadge
              :color="guild.playing ? 'success' : 'neutral'"
              variant="subtle"
              :icon="guild.playing ? 'i-lucide-audio-lines' : 'i-lucide-pause'"
              :label="guild.playing ? 'Playing' : 'Paused'"
            />
          </NuxtLink>
        </div>
      </UCard>
    </template>
  </UContainer>
</template>
