<script setup lang="ts">
import type { Channel } from "~/utils/types";

const props = defineProps<{ channels: Channel[]; kind?: Channel["kind"]; placeholder?: string }>();
const model = defineModel<string | null>({ required: true });

const items = computed(() => {
  const options: { label: string; value: string | null; icon: string; description?: string }[] = [
    { label: "None", value: null, icon: "i-lucide-ban" },
  ];
  for (const channel of props.channels) {
    if (props.kind && channel.kind !== props.kind) {
      continue;
    }
    options.push({
      label: channel.name,
      value: channel.id,
      icon: channel.kind === "voice" ? "i-lucide-volume-2" : "i-lucide-hash",
      description: channel.category || undefined,
    });
  }
  return options;
});
</script>

<template>
  <USelectMenu v-model="model" :items="items" value-key="value" :placeholder="placeholder ?? 'Pick a channel'" :search-input="{ placeholder: 'Search channels' }" class="w-full" />
</template>
