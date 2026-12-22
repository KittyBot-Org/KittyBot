<script setup lang="ts">
import type { NodeStatus } from "~/utils/types";

// The node matrix shows the Lavalink nodes like the shard matrix shows the shards, with the same colors.
const props = defineProps<{ nodes: NodeStatus[] }>();

const looks = {
  up: "bg-success/20 text-success",
  down: "bg-error/20 text-error",
};
const online = computed(() => props.nodes.filter((node) => node.online).length);
const players = (node: NodeStatus) => `${node.players.toLocaleString()} ${node.players === 1 ? "player" : "players"}`;
const ping = (node: NodeStatus) => (node.ping ? `${node.ping}ms` : "No answer");
</script>

<template>
  <UCard>
    <template #header>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="font-semibold">Nodes</h2>
        <div class="flex flex-wrap gap-3 text-sm text-muted">
          <span class="flex items-center gap-1.5"><span class="size-2.5 rounded-sm" :class="looks.up" /> Up {{ online }}</span>
          <span class="flex items-center gap-1.5"><span class="size-2.5 rounded-sm" :class="looks.down" /> Down {{ nodes.length - online }}</span>
        </div>
      </div>
    </template>
    <ul class="grid grid-cols-[repeat(auto-fill,minmax(5rem,1fr))] gap-1.5">
      <li
        v-for="(node, index) in nodes"
        :key="index"
        class="flex aspect-square min-w-0 flex-col items-center justify-center rounded-md p-1.5 text-xs font-medium tabular-nums"
        :class="node.online ? looks.up : looks.down"
      >
        <span class="max-w-full truncate text-sm" :title="node.name">{{ node.name }}</span>
        <span class="opacity-75">{{ node.online ? ping(node) : "Offline" }}</span>
        <span v-if="node.online" class="opacity-75">{{ players(node) }}</span>
      </li>
    </ul>
  </UCard>
</template>
