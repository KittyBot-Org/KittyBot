<script setup lang="ts">
// BuildLink says which build of a service runs, and links to its commit. A build from someone's machine has none.
const props = defineProps<{ version?: string; commit?: string }>();

const { data: config } = useSiteConfig();
const commit = computed(() => (/^[0-9a-f]{40}$/.test(props.commit ?? "") ? props.commit!.slice(0, 7) : ""));
// A tag is worth showing next to the commit, the branch isn't.
const label = computed(() => (commit.value ? [props.version === "master" ? "" : props.version, commit.value].filter(Boolean).join(" · ") : props.version || "unknown"));
</script>

<template>
  <a v-if="commit && config?.source_url" :href="`${config.source_url}/commit/${props.commit}`" target="_blank" rel="noopener" class="font-mono hover:underline">{{ label }}</a>
  <span v-else class="font-mono">{{ label }}</span>
</template>
