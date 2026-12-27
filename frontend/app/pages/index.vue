<script setup lang="ts">
import type { Info } from "~/utils/types";

const { data: info } = useFetch<Info>("/api/info", { lazy: true, server: false });
const { data: config } = useSiteConfig();

const features = [
  { icon: "i-lucide-headphones", title: "Music", description: "High quality music from YouTube, Spotify, SoundCloud and more, with queues, history, liked songs and playlists." },
  { icon: "i-lucide-radio", title: "Web player", description: "Control the music from your browser: search, queue, skip and seek without typing a command." },
  { icon: "i-lucide-shield", title: "Moderation", description: "Members report messages and users, moderators act on them, and AutoMod hits land in the same log." },
  { icon: "i-lucide-tags", title: "Tags", description: "Save messages your server needs again and again, and publish them as their own slash commands." },
  { icon: "i-lucide-door-open", title: "Join & leave messages", description: "Greet new members and say goodbye with your own messages, and give returning members their roles back." },
  { icon: "i-lucide-sparkles", title: "Easy & free", description: "Everything works with slash commands and is 100% free." },
];

const stats = computed(() =>
  info.value
    ? [
        { label: "Servers", value: info.value.guilds },
        { label: "Members", value: info.value.users },
        { label: "Shards", value: info.value.shards },
        { label: "Playing now", value: info.value.players },
        { label: "Commands", value: info.value.commands },
      ]
    : [],
);

// The bot lists that draw an image of KittyBot, which links to voting there.
const widgets = computed(() => config.value?.votes?.filter((vote) => vote.widget) ?? []);
</script>

<template>
  <div>
    <UContainer class="flex flex-col items-center gap-10 py-16 sm:py-24 lg:flex-row lg:justify-center">
      <KittyLogo alt="KittyBot" class="size-56 sm:size-72" />
      <div class="flex flex-col items-center gap-4 text-center lg:items-start lg:text-left">
        <h1 class="font-display text-5xl text-primary sm:text-7xl">KittyBot</h1>
        <p class="text-xl text-muted sm:text-2xl">Music, tags and moderation for your server</p>
        <div class="flex flex-wrap justify-center gap-3">
          <UButton to="/invite" external target="_blank" size="xl" icon="i-simple-icons-discord" label="Add to Discord" />
          <UButton to="/guilds" size="xl" color="neutral" variant="subtle" icon="i-lucide-layout-dashboard" label="Dashboard" />
        </div>
      </div>
    </UContainer>

    <UContainer class="pb-16">
      <UPageGrid>
        <UPageCard v-for="feature in features" :key="feature.title" :icon="feature.icon" :title="feature.title" :description="feature.description" variant="subtle" />
      </UPageGrid>
    </UContainer>

    <UContainer v-if="stats.length" class="pb-16">
      <div class="grid grid-cols-2 gap-4 sm:grid-cols-5">
        <div v-for="stat in stats" :key="stat.label" class="rounded-lg border border-default bg-elevated/40 p-4 text-center">
          <AnimatedNumber :value="stat.value" class="block font-display text-2xl text-primary sm:text-3xl" />
          <span class="text-sm text-muted">{{ stat.label }}</span>
        </div>
      </div>
    </UContainer>

    <UContainer v-if="config?.support_invite || config?.votes?.length" class="pb-20">
      <div class="flex flex-col items-center gap-4 rounded-xl border border-default bg-elevated/40 p-8 text-center">
        <h2 class="text-2xl font-semibold">Need help or have an idea?</h2>
        <p class="text-muted">Join the support server, or vote for KittyBot to help others find it.</p>
        <div class="flex flex-wrap justify-center gap-3">
          <UButton v-if="config?.support_invite" to="/support" external icon="i-simple-icons-discord" label="Support server" />
          <UButton v-for="vote in config?.votes ?? []" :key="vote.url" :to="vote.url" target="_blank" color="neutral" variant="subtle" icon="i-lucide-heart" :label="`Vote on ${vote.name}`" />
        </div>
        <div v-if="widgets.length" class="mt-2 flex flex-wrap items-center justify-center gap-4">
          <a v-for="vote in widgets" :key="vote.url" :href="vote.url" target="_blank" rel="noopener">
            <img :src="vote.widget" :alt="`KittyBot on ${vote.name}`" loading="lazy" class="h-auto max-w-full">
          </a>
        </div>
      </div>
    </UContainer>
  </div>
</template>
