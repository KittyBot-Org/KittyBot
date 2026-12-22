<script setup lang="ts">
import type { Role } from "~/utils/types";

const props = defineProps<{ roles: Role[]; placeholder?: string }>();
const model = defineModel<string | null>({ required: true });

const items = computed(() => [{ label: "None", value: null as string | null }, ...props.roles.map((role) => ({ label: role.name, value: role.id as string | null }))]);
</script>

<template>
  <USelectMenu v-model="model" :items="items" value-key="value" :placeholder="placeholder ?? 'Pick a role'" :search-input="{ placeholder: 'Search roles' }" class="w-full">
    <template #item-leading="{ item }">
      <span class="size-2.5 rounded-full" :style="{ backgroundColor: roleColor(roles.find((role) => role.id === item.value)?.color ?? 0) ?? 'var(--ui-text-dimmed)' }" />
    </template>
  </USelectMenu>
</template>
