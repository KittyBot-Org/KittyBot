<script setup lang="ts">
import type { DevGuilds, ServiceStatus } from "~/utils/types";

definePageMeta({ middleware: "auth" });
useHead({ title: "Dev · KittyBot" });

const { data, status, error, refresh } = useFetch<DevGuilds>("/api/dev/guilds", { lazy: true, server: false });
const { data: services, refresh: refreshServices } = useFetch<ServiceStatus>("/api/status", { lazy: true, server: false });

// What runs, with its build and since when.
const builds = computed(() =>
  services.value
    ? [
        { name: services.value.bots > 1 ? `${services.value.bots} bots` : "Bot", ...services.value.bot },
        { name: services.value.gateways > 1 ? `${services.value.gateways} gateways` : "Gateway", ...services.value.gateway },
        { name: "Website", ...services.value.website },
      ]
    : [],
);
</script>

<template>
  <UContainer class="space-y-6 py-10">
    <div class="flex items-center justify-between">
      <h1 class="text-3xl font-semibold">Dev</h1>
      <UButton icon="i-lucide-refresh-cw" color="neutral" variant="ghost" label="Refresh" :loading="status === 'pending'" @click="(refresh(), refreshServices())" />
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <template v-else-if="data">
      <div class="grid grid-cols-2 gap-4">
        <UCard variant="subtle"><p class="text-sm text-muted">Servers</p><p class="text-2xl font-semibold">{{ data.total_guilds.toLocaleString() }}</p></UCard>
        <UCard variant="subtle"><p class="text-sm text-muted">Playing</p><p class="text-2xl font-semibold">{{ data.players }}</p></UCard>
      </div>

      <div v-if="builds.length" class="grid grid-cols-1 gap-4 sm:grid-cols-3">
        <UCard v-for="build in builds" :key="build.name" variant="subtle">
          <p class="text-sm text-muted">{{ build.name }}</p>
          <p class="truncate text-lg font-semibold"><BuildLink v-if="build.online" :version="build.version" :commit="build.commit" /><template v-else>Offline</template></p>
          <p v-if="build.since" class="truncate text-xs text-dimmed">since {{ formatDate(build.since) }}</p>
        </UCard>
      </div>

      <ShardMatrix :shards="services?.shards ?? []" />

      <section class="space-y-3">
        <h2 class="font-semibold">Nodes</h2>
        <p v-if="!data.nodes?.length" class="text-sm text-muted">No nodes.</p>
        <div v-else class="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
          <NodeCard v-for="node in data.nodes" :key="node.address" :node="node" :others="data.nodes.filter((other) => other !== node)" @moved="(refresh(), refreshServices())" />
        </div>
      </section>

      <UCard>
        <template #header><h2 class="font-semibold">Players</h2></template>
        <p v-if="!data.guilds.length" class="text-sm text-muted">No players right now.</p>
        <div v-else class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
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
