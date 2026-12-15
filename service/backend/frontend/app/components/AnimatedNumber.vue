<script setup lang="ts">
// AnimatedNumber counts up to value, like the old website's stats did.
const props = defineProps<{ value: number }>();
const shown = ref(0);

watch(
  () => props.value,
  (target, from) => {
    const start = from ?? 0;
    const started = performance.now();
    const duration = 1200;
    const step = (now: number) => {
      const progress = Math.min(1, (now - started) / duration);
      const eased = 1 - Math.pow(1 - progress, 3);
      shown.value = Math.round(start + (target - start) * eased);
      if (progress < 1) {
        requestAnimationFrame(step);
      }
    };
    requestAnimationFrame(step);
  },
  { immediate: true },
);
</script>

<template>
  <span class="tabular-nums">{{ shown.toLocaleString() }}</span>
</template>
