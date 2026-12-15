<script setup lang="ts">
import type { Guild } from "~/utils/types";

definePageMeta({ middleware: "auth" });

const route = useRoute();
const id = computed(() => route.params.id as string);
const { data, status, error } = useFetch<Guild>(() => `/api/guilds/${id.value}`, { key: computed(() => `guild-${id.value}`), lazy: true, server: false });

const guild = computed(() => data.value as Guild);
provide(guildKey, guild);

const { data: voiceGuilds } = useVoiceGuilds();

useHead({ title: computed(() => (data.value ? `Music player · ${data.value.name} · KittyBot` : "Music player · KittyBot")) });
</script>

<template>
  <UContainer class="py-8">
    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" :actions="[{ label: 'Pick another server', to: '/player' }]" />
    <div v-else-if="status === 'pending' || !data" class="space-y-4">
      <USkeleton class="h-12 w-64" />
      <USkeleton class="h-64 w-full" />
    </div>
    <template v-else>
      <div class="mb-6 flex items-center gap-3">
        <PlayerSwitcher :guilds="voiceGuilds" :current="data" class="min-w-0 flex-1" />
        <UButton v-if="accessAtLeast(data.access, 'moderator')" :to="`/guilds/${data.id}`" icon="i-lucide-layout-dashboard" label="Dashboard" color="neutral" variant="ghost" class="shrink-0" />
      </div>
      <MusicPlayer />
    </template>
  </UContainer>
</template>
