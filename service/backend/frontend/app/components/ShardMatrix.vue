<script setup lang="ts">
import type { Shard } from "~/utils/types";

// The shard matrix colors each shard by its state, so a disconnected one stands out among hundreds.
const props = defineProps<{ shards: Shard[] }>();

const shardStates: { key: ShardState; label: string; class: string }[] = [
  { key: "ready", label: "Up", class: "bg-success/20 text-success" },
  { key: "starting", label: "Connecting", class: "bg-warning/20 text-warning" },
  { key: "down", label: "Down", class: "bg-error/20 text-error" },
];
const look = (shard: Shard) => shardStates.find((state) => state.key === shardState(shard))!;
const shardCounts = computed(() => {
  const counts: Partial<Record<ShardState, number>> = {};
  for (const shard of props.shards) counts[shardState(shard)] = (counts[shardState(shard)] ?? 0) + 1;
  return counts;
});
</script>

<template>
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
      <UTooltip v-for="shard in shards" :key="shard.id" :text="`${shard.no_bot ? 'No bot' : look(shard).label} · ${shard.ping}ms · ${shard.guilds} servers`">
        <div class="flex aspect-square flex-col items-center justify-center rounded-md text-xs font-medium tabular-nums" :class="look(shard).class">
          <span>{{ shard.id }}</span>
          <span class="text-[10px] opacity-75">{{ shard.ping }}ms</span>
        </div>
      </UTooltip>
    </div>
  </UCard>
</template>
