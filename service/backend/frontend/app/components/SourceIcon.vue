<script setup lang="ts">
// SourceIcon is the logo of a music service in its brand color, white inside where the brand has it.
defineProps<{ source: string }>();
</script>

<template>
  <span class="relative inline-flex shrink-0">
    <span v-if="sourceBackdrop(source)" class="absolute bg-white" :class="sourceBackdrop(source)" />
    <UIcon :name="sourceIcon(source)" class="relative size-full" :style="{ color: sourceColor(source) }" />
  </span>
</template>
