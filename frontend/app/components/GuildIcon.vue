<script setup lang="ts">
const props = defineProps<{ name: string; iconUrl: string | null; size?: "sm" | "md" | "lg" | "xl" | "3xl" }>();

// Discord shows the initials of guilds without an icon.
const initials = computed(() =>
  props.name
    .split(/\s+/)
    .filter(Boolean)
    .map((word) => word[0])
    .join("")
    .slice(0, 3),
);
</script>

<template>
  <UAvatar :src="iconUrl ?? undefined" :alt="name" :text="initials" :size="size ?? 'lg'" />
</template>
