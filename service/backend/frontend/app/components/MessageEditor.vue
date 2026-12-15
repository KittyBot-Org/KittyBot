<script setup lang="ts">
// MessageEditor edits a join or leave message, with its placeholders and a preview of how it looks.
const props = defineProps<{ placeholders: { key: string; description: string; example: string }[]; disabled?: boolean }>();
const model = defineModel<string>({ required: true });

const textarea = useTemplateRef<{ textareaRef: HTMLTextAreaElement }>("textarea");

function insert(key: string) {
  const token = "${" + key + "}";
  const element = textarea.value?.textareaRef;
  if (!element) {
    model.value += token;
    return;
  }
  const start = element.selectionStart ?? model.value.length;
  const end = element.selectionEnd ?? start;
  model.value = model.value.slice(0, start) + token + model.value.slice(end);
  nextTick(() => {
    element.focus();
    element.setSelectionRange(start + token.length, start + token.length);
  });
}

const preview = computed(() => {
  let text = model.value;
  for (const placeholder of props.placeholders) {
    text = text.replaceAll("${" + placeholder.key + "}", placeholder.example);
  }
  return text;
});
</script>

<template>
  <div class="space-y-2">
    <UTextarea ref="textarea" v-model="model" :rows="3" autoresize :maxlength="1500" :disabled="disabled" class="w-full" />
    <div class="flex flex-wrap gap-1.5">
      <UTooltip v-for="placeholder in placeholders" :key="placeholder.key" :text="placeholder.description">
        <UButton size="xs" color="neutral" variant="soft" :label="'${' + placeholder.key + '}'" :disabled="disabled" @click="insert(placeholder.key)" />
      </UTooltip>
    </div>
    <div v-if="model.trim()" class="rounded-md border border-default bg-elevated/50 p-3 text-sm">
      <p class="mb-1 text-xs uppercase tracking-wide text-dimmed">Preview</p>
      <p class="whitespace-pre-wrap break-words">{{ preview }}</p>
    </div>
  </div>
</template>
