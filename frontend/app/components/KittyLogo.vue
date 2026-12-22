<script setup lang="ts">
import open from "~/assets/images/kitty-0.png";
import blink1 from "~/assets/images/kitty-1.png";
import blink2 from "~/assets/images/kitty-2.png";
import blink3 from "~/assets/images/kitty-3.png";

// KittyLogo is the kitty, blinking now and then instead of on a fixed beat. The frames come from KittyBlink.gif:
// eyes open, then three 100 ms frames of the blink.
defineProps<{ alt?: string }>();

const frames = [open, blink1, blink2, blink3];
const frame = ref(0);
let timer: ReturnType<typeof setTimeout> | undefined;

function wait(ms: number) {
  return new Promise<void>((resolve) => (timer = setTimeout(resolve, ms)));
}

async function blink() {
  for (const index of [1, 2, 3]) {
    frame.value = index;
    await wait(100);
  }
  frame.value = 0;
}

let running = false;
async function loop() {
  while (running) {
    // Every 2 to 8 seconds, and once in a while twice in a row, like a real cat.
    await wait(2000 + Math.random() * 6000);
    if (!running) return;
    await blink();
    if (Math.random() < 0.2) {
      await wait(150);
      await blink();
    }
  }
}

onMounted(() => {
  // People who asked for less motion get a kitty that keeps its eyes open.
  if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  running = true;
  loop();
});
onBeforeUnmount(() => {
  running = false;
  clearTimeout(timer);
});
</script>

<template>
  <!-- All frames are stacked and loaded up front, so the blink doesn't flicker while one loads. -->
  <span class="inline-grid">
    <img v-for="(src, index) in frames" :key="index" :src="src" :alt="index === 0 ? (alt ?? '') : ''" :aria-hidden="index === 0 ? undefined : 'true'" class="col-start-1 row-start-1 size-full" :class="{ invisible: frame !== index }" />
  </span>
</template>
