<script setup lang="ts">
import type { Channel } from "~/utils/types";

// ChannelMultiSelect picks several channels of the kinds given, all kinds without any.
const props = defineProps<{ channels: Channel[]; kinds?: Channel["kind"][]; placeholder?: string }>();
const model = defineModel<string[]>({ required: true });

const items = computed(() =>
  props.channels
    .filter((channel) => !props.kinds || props.kinds.includes(channel.kind))
    .map((channel) => ({
      label: channel.name,
      value: channel.id,
      icon: channel.kind === "voice" ? "i-lucide-volume-2" : "i-lucide-hash",
      description: channel.category || undefined,
    })),
);
</script>

<template>
  <USelectMenu v-model="model" :items="items" value-key="value" multiple :placeholder="placeholder ?? 'Pick channels'" :search-input="{ placeholder: 'Search channels' }" class="w-full" />
</template>
