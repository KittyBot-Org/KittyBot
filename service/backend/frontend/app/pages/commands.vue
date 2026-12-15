<script setup lang="ts">
import type { Commands } from "~/utils/types";

useHead({ title: "Commands · KittyBot" });

const { data, status, error } = useFetch<Commands>("/api/commands", { lazy: true, server: false });

// The filter lives in the URL, so a filtered list can be linked and survives a reload.
const route = useRoute();
const router = useRouter();
function queryValue(key: string): string {
  const value = route.query[key];
  return typeof value === "string" ? value : "";
}
function setQuery(key: string, value: string) {
  router.replace({ query: { ...route.query, [key]: value || undefined } });
}
const search = computed({
  get: () => queryValue("q"),
  set: (value: string) => setQuery("q", value),
});
const category = computed({
  get: () => queryValue("category") || "All",
  set: (value: string) => setQuery("category", value === "All" ? "" : value),
});

const categories = computed(() => ["All", ...(data.value?.categories ?? []), ...(data.value?.commands.some((command) => command.category === "Other") ? ["Other"] : [])]);

type Kind = Commands["commands"][number]["kind"];
const kindValues: Kind[] = ["slash", "message", "user"];
const kind = computed({
  get: (): Kind | "" => kindValues.find((value) => value === queryValue("type")) ?? "",
  set: (value: Kind | "") => setQuery("type", value),
});

const commands = computed(() => {
  const query = search.value.trim().toLowerCase();
  return (data.value?.commands ?? []).filter(
    (command) =>
      (category.value === "All" || command.category === category.value) &&
      (!kind.value || command.kind === kind.value) &&
      (!query || command.name.toLowerCase().includes(query) || command.description.toLowerCase().includes(query)),
  );
});

function usage(command: Commands["commands"][number]): string {
  if (command.kind !== "slash") {
    // Where Discord lists it: right-click (or long-press) a message or member, then Apps.
    return "Apps › " + command.name;
  }
  return "/" + command.name + command.options.map((option) => (option.required ? ` <${option.name}>` : ` [${option.name}]`)).join("");
}

// Discord's names for the commands in the right-click menu.
// What each kind of command is called, how its chip looks, and where Discord lists it.
const kinds = {
  slash: { label: "Slash command", filter: "Slash", icon: "i-lucide-square-slash", color: "primary", hint: "" },
  message: { label: "Message command", filter: "Message", icon: "i-lucide-message-square", color: "secondary", hint: "Right-click a message (long-press on mobile), then Apps." },
  user: { label: "User command", filter: "User", icon: "i-lucide-user", color: "info", hint: "Right-click a member (long-press on mobile), then Apps." },
} as const;
</script>

<template>
  <UContainer class="py-10">
    <h1 class="mb-2 text-3xl font-semibold">Commands</h1>
    <p class="mb-6 text-muted">Everything KittyBot can do. Options in &lt;angle brackets&gt; are required, ones in [square brackets] optional.</p>

    <div class="mb-6 flex flex-col gap-3 sm:flex-row">
      <UInput v-model="search" icon="i-lucide-search" placeholder="Search commands" class="sm:w-80" />
      <div class="flex flex-wrap gap-1.5">
        <UButton v-for="name in categories" :key="name" :label="name" size="sm" :variant="category === name ? 'solid' : 'soft'" :color="category === name ? 'primary' : 'neutral'" @click="category = name" />
      </div>
    </div>
    <div class="-mt-3 mb-6 flex flex-wrap gap-1.5">
      <UButton label="All types" size="sm" :variant="!kind ? 'solid' : 'soft'" :color="!kind ? 'primary' : 'neutral'" @click="kind = ''" />
      <UButton
        v-for="value in kindValues"
        :key="value"
        :label="kinds[value].filter"
        :icon="kinds[value].icon"
        size="sm"
        :variant="kind === value ? 'solid' : 'soft'"
        :color="kind === value ? kinds[value].color : 'neutral'"
        @click="kind = value"
      />
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending'" class="space-y-3">
      <USkeleton v-for="i in 6" :key="i" class="h-20 w-full" />
    </div>
    <!-- Columns instead of a grid, so a long command doesn't stretch the one next to it. -->
    <div v-else class="gap-3 md:columns-2">
      <UCard v-for="command in commands" :key="command.name" variant="subtle" class="mb-3 break-inside-avoid">
        <div class="flex items-start justify-between gap-3">
          <code class="font-semibold text-primary">{{ usage(command) }}</code>
          <div class="flex shrink-0 gap-1">
            <UBadge :label="kinds[command.kind].label" :icon="kinds[command.kind].icon" :color="kinds[command.kind].color" variant="subtle" />
            <UBadge :label="command.category" color="neutral" variant="soft" />
          </div>
        </div>
        <p v-if="command.description" class="mt-2 text-sm text-muted">{{ command.description }}</p>
        <p v-if="kinds[command.kind].hint" class="mt-2 text-sm text-dimmed">{{ kinds[command.kind].hint }}</p>
        <ul v-if="command.options.length" class="mt-2 space-y-0.5 text-sm">
          <li v-for="option in command.options" :key="option.name">
            <span class="font-medium">{{ option.name }}</span>
            <span class="text-dimmed"> · {{ option.description }}</span>
          </li>
        </ul>
        <p v-if="command.ephemeral" class="mt-2 flex items-center gap-1.5 text-sm text-dimmed">
          <UIcon name="i-lucide-eye-off" class="size-4 shrink-0" />
          Set ephemeral to see the reply alone.
        </p>
        <div v-if="command.permissions.length" class="mt-3 flex flex-wrap gap-1">
          <UBadge v-for="permission in command.permissions" :key="permission" :label="permission" size="sm" color="warning" variant="subtle" icon="i-lucide-lock" />
        </div>
      </UCard>
      <p v-if="!commands.length" class="text-muted">No commands match that.</p>
    </div>
  </UContainer>
</template>
