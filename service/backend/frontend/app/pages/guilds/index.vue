<script setup lang="ts">
import type { GuildSummary } from "~/utils/types";

definePageMeta({ middleware: "auth" });
useHead({ title: "Your servers · KittyBot" });

const { data: guilds, status, error, refresh } = useFetch<GuildSummary[]>("/api/guilds", { lazy: true, server: false });
const search = ref("");

const filtered = computed(() => {
  const query = search.value.trim().toLowerCase();
  return (guilds.value ?? []).filter((guild) => !query || guild.name.toLowerCase().includes(query));
});

function inviteURL(guild: GuildSummary): string {
  return `/invite?guild_id=${guild.id}`;
}

// Adding the bot happens in another tab, so look again when the user comes back from it.
const inviting = ref(false);
function onFocus() {
  if (!inviting.value) return;
  inviting.value = false;
  refresh();
}
onMounted(() => window.addEventListener("focus", onFocus));
onBeforeUnmount(() => window.removeEventListener("focus", onFocus));

const accessLabels: Record<string, string> = { admin: "Admin", moderator: "Moderator", member: "Member" };
</script>

<template>
  <UContainer class="py-10">
    <div class="mb-6 flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
      <div>
        <h1 class="text-3xl font-semibold">Your servers</h1>
        <p class="text-muted">Pick a server to change its settings, moderate it, or control the music.</p>
      </div>
      <UInput v-model="search" autofocus icon="i-lucide-search" placeholder="Search servers" class="sm:w-64" @keydown.esc="search = ''" />
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" :actions="[{ label: 'Try again', onClick: () => refresh() }]" />
    <div v-else-if="status === 'pending' && !guilds" class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
      <USkeleton v-for="i in 6" :key="i" class="h-20" />
    </div>
    <template v-else>
      <div class="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-3">
        <template v-for="guild in filtered" :key="guild.id">
          <NuxtLink v-if="guild.joined" :to="`/guilds/${guild.id}`" class="flex items-center gap-3 rounded-lg border border-default bg-elevated/40 p-4 transition hover:border-primary hover:bg-elevated">
            <GuildIcon :name="guild.name" :icon-url="guild.icon_url" />
            <div class="min-w-0 flex-1">
              <p class="truncate font-medium">{{ guild.name }}</p>
              <p class="text-sm text-muted">{{ accessLabels[guild.access] }}</p>
            </div>
            <UIcon name="i-lucide-chevron-right" class="size-5 text-dimmed" />
          </NuxtLink>
          <a v-else :href="inviteURL(guild)" target="_blank" rel="noopener" @click="inviting = true" class="flex items-center gap-3 rounded-lg border border-dashed border-default p-4 opacity-75 transition hover:border-primary hover:opacity-100">
            <GuildIcon :name="guild.name" :icon-url="guild.icon_url" class="grayscale" />
            <div class="min-w-0 flex-1">
              <p class="truncate font-medium">{{ guild.name }}</p>
              <p class="text-sm text-muted">Add KittyBot</p>
            </div>
            <UIcon name="i-lucide-plus" class="size-5 text-dimmed" />
          </a>
        </template>
      </div>
      <p v-if="!filtered.length" class="mt-6 text-muted">
        {{ search ? "No servers match that." : "You aren't in any server with KittyBot, and don't manage one to add it to." }}
      </p>
    </template>
  </UContainer>
</template>
