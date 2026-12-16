<script setup lang="ts">
import type { Info, PartStatus, ServiceStatus } from "~/utils/types";

// The public status page. It checks again on its own while it is open.
useHead({ title: "Status · KittyBot" });

const { data, error, refresh } = useFetch<ServiceStatus>("/api/status", { lazy: true, server: false });
const { data: info } = useFetch<Info>("/api/info", { lazy: true, server: false });

const now = ref(Date.now());
let timer: ReturnType<typeof setInterval> | undefined;
onMounted(() => {
  timer = setInterval(() => {
    now.value = Date.now();
    if (document.visibilityState === "visible") refresh();
  }, 15_000);
});
onBeforeUnmount(() => clearInterval(timer));

type State = "up" | "partly" | "down";
interface Part {
  name: string;
  description: string;
  icon: string;
  state: State;
  detail: string;
  // build is set for KittyBot's own parts.
  build?: PartStatus;
}

const looks = {
  up: { label: "Online", color: "success", icon: "i-lucide-circle-check" },
  partly: { label: "Problems", color: "warning", icon: "i-lucide-triangle-alert" },
  down: { label: "Offline", color: "error", icon: "i-lucide-circle-x" },
} as const;

// stateOf sums up how many of something work.
function stateOf(working: number, total: number): State {
  if (!working) return "down";
  return working < total ? "partly" : "up";
}
const uptime = (part: Pick<PartStatus, "online" | "since">) => (part.online && part.since ? `Up for ${formatUptime(part.since, now.value)}` : "");

const parts = computed<Part[]>(() => {
  // Without an answer the website itself is down, and it can't tell about the rest.
  if (!data.value || error.value) return [];
  const { website, bot, bots, gateway, gateways, shards, nodes } = data.value;
  const ready = shards.filter((shard) => shardState({ ...shard, no_bot: false }) === "ready");
  const ping = ready.length ? Math.round(ready.reduce((sum, shard) => sum + shard.ping, 0) / ready.length) : 0;
  const online = nodes.filter((node) => node.online);
  return [
    { name: "Bot", description: "Commands and buttons", icon: "i-lucide-bot", state: bot.online ? (shards.some((shard) => shard.no_bot) ? "partly" : "up") : "down", detail: [uptime(bot), bots > 1 ? `${bots} bots` : ""].filter(Boolean).join(" · "), build: bot },
    {
      name: "Discord connection",
      description: "How the bot hears from your server",
      icon: "i-lucide-radio-tower",
      state: gateway.online ? stateOf(ready.length, shards.length) : "down",
      detail: ready.length ? [uptime(gateway), gateways > 1 ? `${gateways} gateways` : "", `${ready.length} of ${shards.length} shards`, `${ping}ms`].filter(Boolean).join(" · ") : "",
      build: gateway,
    },
    {
      name: "Music",
      description: "Playing songs",
      icon: "i-lucide-music",
      state: stateOf(online.length, nodes.length),
      detail: online.length && nodes.length === 1 ? uptime(online[0]!) : online.length ? `${online.length} of ${nodes.length} nodes` : "",
    },
    { name: "Website", description: "This page and the web player", icon: "i-lucide-globe", state: website.online ? "up" : "down", detail: uptime(website), build: website },
  ];
});

const overall = computed(() => {
  if (error.value) return { state: "down" as State, title: "The website can't be reached right now" };
  const broken = parts.value.filter((part) => part.state !== "up");
  if (!broken.length) return { state: "up" as State, title: "Everything is working" };
  const names = broken.map((part) => part.name).join(", ");
  return { state: broken.some((part) => part.state === "down") ? ("down" as State) : ("partly" as State), title: `Problems with: ${names}` };
});
</script>

<template>
  <UContainer class="max-w-4xl space-y-6 py-10">
    <h1 class="text-3xl font-semibold">Status</h1>

    <div v-if="!data && !error" class="space-y-4">
      <USkeleton class="h-16 w-full" />
      <USkeleton class="h-64 w-full" />
    </div>
    <template v-else>
      <UAlert
        :color="looks[overall.state].color"
        variant="subtle"
        :icon="looks[overall.state].icon"
        :title="overall.title"
        :description="data && !error ? `Checked at ${new Date(data.checked_at).toLocaleTimeString()}` : 'This page tries again every 15 seconds.'"
      />

      <UCard v-if="parts.length" :ui="{ body: 'p-0 sm:p-0' }">
        <ul class="divide-y divide-default">
          <li v-for="part in parts" :key="part.name" class="flex items-center gap-4 p-4">
            <UIcon :name="part.icon" class="size-5 shrink-0 text-muted" />
            <div class="min-w-0 flex-1">
              <p class="font-medium">{{ part.name }}</p>
              <p class="text-sm text-muted">
                {{ part.detail || part.description }}
                <template v-if="part.build?.version"> · <BuildLink :version="part.build.version" :commit="part.build.commit" /></template>
              </p>
            </div>
            <UBadge :color="looks[part.state].color" variant="subtle" :icon="looks[part.state].icon" :label="looks[part.state].label" />
          </li>
        </ul>
      </UCard>

      <div v-if="info" class="grid grid-cols-2 gap-4">
        <UCard variant="subtle"><p class="text-sm text-muted">Servers</p><p class="text-2xl font-semibold">{{ info.guilds.toLocaleString() }}</p></UCard>
        <UCard variant="subtle"><p class="text-sm text-muted">Members</p><p class="text-2xl font-semibold">{{ info.users.toLocaleString() }}</p></UCard>
      </div>

      <ShardMatrix v-if="data && !error" :shards="data.shards" />

      <UCard v-if="data?.nodes.length && !error">
        <template #header><h2 class="font-semibold">Nodes</h2></template>
        <ul class="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <li v-for="(node, index) in data.nodes" :key="index" class="flex items-center gap-3 rounded-lg border border-default p-3">
            <span class="size-2.5 shrink-0 rounded-full" :class="node.online ? 'bg-success' : 'bg-error'" />
            <div class="min-w-0">
              <p class="truncate font-medium">{{ node.name }}</p>
              <p class="text-sm text-muted tabular-nums">
                <template v-if="node.online">{{ node.ping ? `${node.ping}ms` : "No answer" }} · {{ node.players }} {{ node.players === 1 ? "player" : "players" }}</template>
                <template v-else>Offline</template>
              </p>
            </div>
          </li>
        </ul>
      </UCard>
    </template>
  </UContainer>
</template>
