<script setup lang="ts">
useHead({ title: "Not found · KittyBot" });
</script>

<template>
  <UContainer class="flex flex-col items-center gap-4 py-24 text-center">
    <p class="font-display text-7xl text-primary">404</p>
    <h1 class="text-2xl font-semibold">This page wandered off</h1>
    <p class="text-muted">Like cats do. Try the home page instead.</p>
    <UButton to="/" icon="i-lucide-house" label="Home" />
  </UContainer>
</template>
