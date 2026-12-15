<script setup lang="ts">
import type { Tag } from "~/utils/types";

const guild = useGuild();
const { run, pending } = useApiAction();

const base = computed(() => `/api/guilds/${guild.value.id}/tags`);
const { data: tags, status, error } = useFetch<Tag[]>(base, { lazy: true, server: false, default: () => [] });

const search = ref("");
const filtered = computed(() => {
  const query = search.value.trim().toLowerCase();
  return tags.value.filter((tag) => !query || tag.name.includes(query) || tag.content.toLowerCase().includes(query));
});

// The editor creates a tag when editing is null, and edits that tag otherwise.
const editorOpen = ref(false);
const editing = ref<Tag | null>(null);
const editorName = ref("");
const editorContent = ref("");
const namePattern = /^[a-z0-9_-]{1,32}$/;
const nameValid = computed(() => namePattern.test(editorName.value.trim().toLowerCase()));

function openEditor(tag: Tag | null) {
  editing.value = tag;
  editorName.value = tag?.name ?? "";
  editorContent.value = tag?.content ?? "";
  editorOpen.value = true;
}

function replace(tag: Tag) {
  const index = tags.value.findIndex((existing) => existing.id === tag.id);
  if (index === -1) {
    tags.value = [...tags.value, tag].sort((a, b) => a.name.localeCompare(b.name));
  } else {
    tags.value = tags.value.map((existing) => (existing.id === tag.id ? tag : existing));
  }
}

async function saveTag() {
  const body = { name: editorName.value.trim().toLowerCase(), content: editorContent.value };
  const tag = editing.value
    ? await run(() => $fetch<Tag>(`${base.value}/${editing.value!.id}`, { method: "PATCH", body }), "Tag saved")
    : await run(() => $fetch<Tag>(base.value, { method: "POST", body }), "Tag created");
  if (tag) {
    replace(tag);
    editorOpen.value = false;
  }
}

const deleting = ref<Tag | null>(null);
async function deleteTag() {
  const tag = deleting.value;
  if (!tag) {
    return;
  }
  const done = await run(() => $fetch(`${base.value}/${tag.id}`, { method: "DELETE" }).then(() => true), `Deleted ${tag.name}`);
  if (done) {
    tags.value = tags.value.filter((existing) => existing.id !== tag.id);
    deleting.value = null;
  }
}

const publishing = ref<Tag | null>(null);
const publishDescription = ref("");
function openPublish(tag: Tag) {
  publishing.value = tag;
  publishDescription.value = "";
}
async function publish() {
  const tag = publishing.value;
  if (!tag) {
    return;
  }
  const result = await run(() => $fetch<Tag>(`${base.value}/${tag.id}/publish`, { method: "POST", body: { description: publishDescription.value } }), `Published /${tag.name}`);
  if (result) {
    replace(result);
    publishing.value = null;
  }
}
async function unpublish(tag: Tag) {
  const result = await run(() => $fetch<Tag>(`${base.value}/${tag.id}/publish`, { method: "DELETE" }), `Unpublished /${tag.name}`);
  if (result) {
    replace(result);
  }
}
</script>

<template>
  <div>
    <div class="mb-6 flex flex-col justify-between gap-3 sm:flex-row sm:items-center">
      <div>
        <h1 class="text-2xl font-semibold">Tags</h1>
        <p class="text-sm text-muted">Saved messages members send with <code>/tag</code>. Published tags are also their own slash command.</p>
      </div>
      <div class="flex gap-2">
        <UInput v-model="search" icon="i-lucide-search" placeholder="Search tags" />
        <UButton icon="i-lucide-plus" label="New tag" @click="openEditor(null)" />
      </div>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending'" class="space-y-3">
      <USkeleton v-for="i in 4" :key="i" class="h-24 w-full" />
    </div>
    <div v-else-if="!tags.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">
      No tags yet. Create one here or with <code>/tags create</code>.
    </div>
    <div v-else class="space-y-3">
      <UCard v-for="tag in filtered" :key="tag.id" variant="subtle">
        <div class="flex flex-col gap-3 sm:flex-row sm:items-start">
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <span class="font-semibold">{{ tag.name }}</span>
              <UBadge v-if="tag.published" :label="`/${tag.name}`" color="primary" variant="subtle" size="sm" icon="i-lucide-slash" />
            </div>
            <p class="mt-1 line-clamp-3 whitespace-pre-wrap break-words text-sm text-muted">{{ tag.content }}</p>
            <p class="mt-2 flex items-center gap-1.5 text-xs text-dimmed">
              <UAvatar :src="tag.owner.avatar_url" size="3xs" />
              {{ tag.owner.name }} · {{ formatDate(tag.updated_at) }}
            </p>
          </div>
          <div class="flex shrink-0 gap-1">
            <UButton v-if="tag.published" size="sm" color="neutral" variant="ghost" icon="i-lucide-eye-off" label="Unpublish" :disabled="pending" @click="unpublish(tag)" />
            <UButton v-else size="sm" color="neutral" variant="ghost" icon="i-lucide-slash" label="Publish" @click="openPublish(tag)" />
            <UButton size="sm" color="neutral" variant="ghost" icon="i-lucide-pencil" aria-label="Edit" @click="openEditor(tag)" />
            <UButton size="sm" color="error" variant="ghost" icon="i-lucide-trash-2" aria-label="Delete" @click="deleting = tag" />
          </div>
        </div>
      </UCard>
      <p v-if="!filtered.length" class="text-muted">No tags match that.</p>
    </div>

    <UModal v-model:open="editorOpen" :title="editing ? `Edit ${editing.name}` : 'New tag'">
      <template #body>
        <div class="space-y-4">
          <UFormField label="Name" description="1-32 characters of a-z, 0-9, _ or -" :error="editorName && !nameValid ? 'That name won\'t work' : undefined">
            <UInput v-model="editorName" class="w-full" :maxlength="32" />
          </UFormField>
          <UFormField label="Content" :hint="`${editorContent.length}/2000`">
            <UTextarea v-model="editorContent" class="w-full" :rows="6" autoresize :maxlength="2000" />
          </UFormField>
        </div>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="editorOpen = false" />
          <UButton :label="editing ? 'Save' : 'Create'" :loading="pending" :disabled="!nameValid || !editorContent.trim()" @click="saveTag" />
        </div>
      </template>
    </UModal>

    <UModal :open="!!publishing" :title="`Publish /${publishing?.name}`" description="Members can then send the tag with its own slash command." @update:open="(open) => !open && (publishing = null)">
      <template #body>
        <UFormField label="Command description" :hint="`${publishDescription.length}/100`">
          <UInput v-model="publishDescription" class="w-full" :maxlength="100" placeholder="What the tag is about" />
        </UFormField>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="publishing = null" />
          <UButton label="Publish" :loading="pending" :disabled="!publishDescription.trim()" @click="publish" />
        </div>
      </template>
    </UModal>

    <UModal :open="!!deleting" :title="`Delete ${deleting?.name}?`" description="This can't be undone. A published tag's command goes too." @update:open="(open) => !open && (deleting = null)">
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Delete" color="error" :loading="pending" @click="deleteTag" />
        </div>
      </template>
    </UModal>
  </div>
</template>
