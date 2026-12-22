<script setup lang="ts">
import type { NavigationMenuItem } from "@nuxt/ui";
import type { Guild } from "~/utils/types";

definePageMeta({ middleware: "auth" });

const route = useRoute();
const id = computed(() => route.params.id as string);
const { data, status, error } = useFetch<Guild>(() => `/api/guilds/${id.value}`, { key: computed(() => `guild-${id.value}`), lazy: true, server: false });

const guild = computed(() => data.value as Guild);
provide(guildKey, guild);

useHead({ title: computed(() => (data.value ? `${data.value.name} · KittyBot` : "KittyBot")) });

const links = computed<NavigationMenuItem[]>(() => {
  if (!data.value) {
    return [];
  }
  const base = `/guilds/${data.value.id}`;
  const items: NavigationMenuItem[] = [{ label: "Overview", icon: "i-lucide-layout-grid", to: base, exact: true }];
  if (accessAtLeast(data.value.access, "moderator")) {
    items.push({ label: "Moderation", icon: "i-lucide-shield", to: `${base}/moderation` });
  }
  if (accessAtLeast(data.value.access, "admin")) {
    items.push({ label: "Tags", icon: "i-lucide-tags", to: `${base}/tags` }, { label: "Settings", icon: "i-lucide-settings", to: `${base}/settings` });
  }
  // The music player lives under /player, with its own link in the header and the overview's music card.
  return items;
});
</script>

<template>
  <UContainer class="py-8">
    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" :actions="[{ label: 'Your servers', to: '/guilds' }]" />
    <div v-else-if="status === 'pending' || !data" class="space-y-4">
      <USkeleton class="h-12 w-64" />
      <USkeleton class="h-64 w-full" />
    </div>
    <div v-else class="flex flex-col gap-6 lg:flex-row">
      <aside class="shrink-0 lg:w-56">
        <NuxtLink to="/guilds" class="mb-4 flex items-center gap-1 text-sm text-muted hover:text-default">
          <UIcon name="i-lucide-arrow-left" class="size-4" /> Your servers
        </NuxtLink>
        <div class="mb-4 flex items-center gap-3">
          <GuildIcon :name="data.name" :icon-url="data.icon_url" />
          <p class="min-w-0 truncate font-semibold">{{ data.name }}</p>
        </div>
        <UNavigationMenu :items="links" orientation="vertical" class="max-lg:hidden" />
        <UNavigationMenu :items="links" class="lg:hidden" />
      </aside>
      <div class="min-w-0 flex-1">
        <NuxtPage :guild="guild" />
      </div>
    </div>
  </UContainer>
</template>
