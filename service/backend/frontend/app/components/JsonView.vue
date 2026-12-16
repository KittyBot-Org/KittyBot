<script setup lang="ts">
// JsonView shows a value as formatted JSON with highlighted syntax.
const props = defineProps<{ value: unknown }>();

const text = computed(() => JSON.stringify(props.value, null, 2));

interface Token {
  text: string;
  class?: string;
}

const tokens = computed<Token[]>(() => {
  const result: Token[] = [];
  let end = 0;
  // A string with a colon after it is a key.
  for (const match of text.value.matchAll(/("(?:\\.|[^"\\])*")(?=(\s*:)?)|\b(?:true|false|null)\b|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g)) {
    if (match.index > end) result.push({ text: text.value.slice(end, match.index) });
    result.push({ text: match[0], class: match[1] ? (match[2] ? "text-primary" : "text-success") : /^[tfn]/.test(match[0]) ? "text-error" : "text-warning" });
    end = match.index + match[0].length;
  }
  result.push({ text: text.value.slice(end) });
  return result;
});

const copied = ref(false);
async function copy() {
  await navigator.clipboard.writeText(text.value);
  copied.value = true;
  setTimeout(() => (copied.value = false), 2000);
}
</script>

<template>
  <div class="relative">
    <UButton class="absolute top-2 right-6" size="xs" color="neutral" variant="subtle" :icon="copied ? 'i-lucide-check' : 'i-lucide-copy'" :label="copied ? 'Copied' : 'Copy'" @click="copy" />
    <pre class="max-h-[70vh] overflow-auto rounded-md bg-elevated/50 p-4 font-mono text-xs leading-relaxed text-muted" tabindex="0"><code><span v-for="(token, index) in tokens" :key="index" :class="token.class">{{ token.text }}</span></code></pre>
  </div>
</template>
