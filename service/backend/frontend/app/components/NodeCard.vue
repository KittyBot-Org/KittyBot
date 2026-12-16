<script setup lang="ts">
import type { DevNode } from "~/utils/types";

// NodeCard shows everything a Lavalink node tells about itself, for the dev page.
const props = defineProps<{ node: DevNode }>();

const mebibytes = (bytes: number) => `${Math.round(bytes / 1024 / 1024).toLocaleString()} MiB`;
const percent = (share: number) => `${(share * 100).toFixed(1)}%`;

const numbers = computed(() => {
  const { stats, players, ping, uptime } = props.node;
  const { memory, cpu, frameStats } = stats;
  return [
    { label: "Ping", value: ping ? `${ping}ms` : "No answer" },
    { label: "Uptime", value: uptime ? formatUptime(new Date(Date.now() - uptime).toISOString()) : "Unknown" },
    { label: "KittyBot's players", value: players.toLocaleString() },
    { label: "All players", value: `${stats.players.toLocaleString()}, ${stats.playingPlayers.toLocaleString()} playing` },
    { label: "CPU", value: `${percent(cpu.lavalinkLoad)} Lavalink, ${percent(cpu.systemLoad)} system` },
    { label: "Cores", value: cpu.cores.toLocaleString() },
    { label: "Memory used", value: `${mebibytes(memory.used)} of ${mebibytes(memory.reservable)}` },
    { label: "Memory allocated", value: `${mebibytes(memory.allocated)}, ${mebibytes(memory.free)} free` },
    // Lavalink counts these per minute and player.
    { label: "Frames", value: frameStats ? `${frameStats.sent} sent, ${frameStats.nulled} nulled, ${frameStats.deficit} missing` : "Nothing plays" },
  ];
});

const build = computed(() => {
  const info = props.node.info;
  if (!info) return [];
  return [
    { label: "Built", value: formatDate(new Date(info.buildTime).toISOString()) },
    { label: "Commit", value: `${info.git.commit} on ${info.git.branch}` },
    { label: "Committed", value: formatDate(new Date(info.git.commitTime).toISOString()) },
    { label: "Java", value: info.jvm },
    { label: "Lavaplayer", value: info.lavaplayer },
  ];
});

const lists = computed(() => {
  const info = props.node.info;
  if (!info) return [];
  return [
    { label: "Plugins", values: (info.plugins ?? []).map((plugin) => `${plugin.name} ${plugin.version}`) },
    { label: "Sources", values: info.sourceManagers ?? [] },
    { label: "Filters", values: info.filters ?? [] },
  ];
});
</script>

<template>
  <UCard>
    <template #header>
      <div class="flex items-center justify-between gap-3">
        <div class="min-w-0">
          <p class="truncate font-semibold">{{ node.name }} <span v-if="node.info" class="font-mono text-sm font-normal text-muted">{{ node.info.version.semver }}</span></p>
          <p class="truncate text-sm text-muted">{{ node.address }}</p>
        </div>
        <div class="flex shrink-0 items-center gap-2">
          <UModal v-if="node.info" :title="node.name" description="What the node answers on /v4/info" :ui="{ content: 'max-w-3xl' }">
            <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-braces" label="JSON" />
            <template #body><JsonView :value="node.info" /></template>
          </UModal>
          <UBadge :color="node.online ? 'success' : 'error'" variant="subtle" :label="node.online ? 'Online' : 'Offline'" />
        </div>
      </div>
    </template>
    <p v-if="!node.online" class="text-sm text-muted">KittyBot isn't connected to this node.</p>
    <div v-else class="space-y-4 text-sm">
      <dl class="grid grid-cols-2 gap-x-4 gap-y-3">
        <div v-for="entry in numbers" :key="entry.label" class="min-w-0">
          <dt class="text-muted">{{ entry.label }}</dt>
          <dd class="wrap-break-word tabular-nums">{{ entry.value }}</dd>
        </div>
        <div v-for="entry in build" :key="entry.label" class="min-w-0">
          <dt class="text-muted">{{ entry.label }}</dt>
          <dd class="wrap-break-word">{{ entry.value }}</dd>
        </div>
      </dl>
      <div v-for="list in lists" :key="list.label">
        <p class="mb-1 text-muted">{{ list.label }}</p>
        <div class="flex flex-wrap gap-1.5">
          <UBadge v-for="value in list.values" :key="value" color="neutral" variant="soft" :label="value" />
          <span v-if="!list.values.length">None</span>
        </div>
      </div>
    </div>
  </UCard>
</template>
