<script setup lang="ts">
import type { Selection } from "~/composables/useSelection";

// SelectionBar sits above a track list with the actions for the selected songs in its slot. It stays while the list
// has songs and keeps to one line, so selecting doesn't make the list jump; the actions only show once something is
// selected. Its checkbox lines up with the rows': with nothing selected it selects all, otherwise it clears the selection.
const props = defineProps<{ selection: Pick<Selection, "count" | "total" | "allSelected" | "clear" | "selectAll"> }>();

const icon = computed(() => {
  if (props.selection.allSelected.value) return "i-lucide-square-check";
  return props.selection.count.value ? "i-lucide-square-minus" : "i-lucide-square";
});
</script>

<template>
  <div v-if="props.selection.total.value" class="mb-2 flex items-center gap-2 sm:gap-3 rounded-md bg-elevated px-2 py-1.5">
    <button
      type="button"
      role="checkbox"
      :aria-checked="props.selection.allSelected.value ? 'true' : props.selection.count.value ? 'mixed' : 'false'"
      :aria-label="props.selection.count.value ? 'Select none' : 'Select all'"
      class="flex shrink-0 items-center p-1"
      :class="props.selection.count.value ? 'text-primary' : 'text-dimmed hover:text-default'"
      @click="props.selection.count.value ? props.selection.clear() : props.selection.selectAll()"
    >
      <UIcon :name="icon" class="size-4" />
    </button>
    <span class="min-w-0 flex-1 truncate text-sm" :class="props.selection.count.value ? 'font-medium' : 'text-muted'">
      {{ props.selection.count.value ? `${props.selection.count.value} selected` : "Select" }}
    </span>
    <!-- Without a selection the actions are hidden but keep their space, so the bar's height never changes. A disabled
    fieldset also takes them out of the tab order, whatever their own state. -->
    <fieldset :disabled="!props.selection.count.value" class="flex shrink-0 gap-1" :class="{ invisible: !props.selection.count.value }">
      <slot />
    </fieldset>
  </div>
</template>
