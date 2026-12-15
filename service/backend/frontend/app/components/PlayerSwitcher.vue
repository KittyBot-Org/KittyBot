<script setup lang="ts">
import type { VoiceGuild } from "~/utils/types";

// The servers where the user or KittyBot is in voice, so they can jump between players. The open server stays in the list even
// after they leave its voice channel, so it doesn't vanish under them.
const props = defineProps<{ guilds: VoiceGuild[]; current?: { id: string; name: string; icon_url: string | null } }>();

const items = computed(() => {
  const guilds = [...props.guilds];
  if (props.current && !guilds.some((guild) => guild.id === props.current!.id)) {
    guilds.unshift({ ...props.current, channel: "", joined: false });
  }
  return guilds;
});
</script>

<template>
  <div class="flex items-center gap-2 overflow-x-auto pb-1">
    <NuxtLink
      v-for="guild in items"
      :key="guild.id"
      :to="`/player/${guild.id}`"
      class="flex shrink-0 items-center gap-2 rounded-full border py-1 pr-3 pl-1 transition"
      :class="guild.id === current?.id ? 'border-primary bg-primary/10' : 'border-default hover:border-primary hover:bg-elevated'"
    >
      <GuildIcon :name="guild.name" :icon-url="guild.icon_url" size="sm" />
      <span class="max-w-48 truncate text-sm font-medium">{{ guild.name }}</span>
      <span v-if="guild.channel" class="flex items-center gap-1 text-xs text-muted" :title="guild.joined ? 'You are in this voice channel' : 'KittyBot is in this voice channel, you are not'">
        <UIcon :name="guild.joined ? 'i-lucide-volume-2' : 'i-lucide-bot'" class="size-3.5" />{{ guild.channel }}
      </span>
    </NuxtLink>
  </div>
</template>
