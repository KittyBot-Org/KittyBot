<script setup lang="ts">
definePageMeta({ middleware: "auth" });
useHead({ title: "Music player · KittyBot" });

const { data: guilds, status, error, refresh } = useVoiceGuilds();

// With one voice channel there is nothing to pick, so open its player right away.
watch(
  guilds,
  (list) => {
    if (list?.length === 1) navigateTo(`/player/${list[0]!.id}`, { replace: true });
  },
  { immediate: true },
);
</script>

<template>
  <UContainer class="py-10">
    <h1 class="text-3xl font-semibold">Music player</h1>
    <p class="mb-6 text-muted">Pick the server whose music you want to control.</p>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" :actions="[{ label: 'Try again', onClick: () => refresh() }]" />
    <USkeleton v-else-if="status === 'pending' && !guilds.length" class="h-9 w-80 rounded-full" />
    <PlayerSwitcher v-else-if="guilds.length" :guilds="guilds" />
    <UCard v-else variant="subtle">
      <div class="flex flex-col items-center gap-3 py-6 text-center">
        <UIcon name="i-lucide-headphones" class="size-10 text-primary" />
        <p class="font-medium">You aren't in a voice channel</p>
        <p class="max-w-md text-sm text-muted">Join a voice channel in a server with KittyBot. It shows up here by itself.</p>
        <UButton icon="i-lucide-refresh-cw" label="Check again" color="neutral" variant="subtle" :loading="status === 'pending'" @click="refresh()" />
      </div>
    </UCard>
  </UContainer>
</template>
