<script setup lang="ts">
import type { Channel, Role, Settings, SettingsResponse } from "~/utils/types";

const guild = useGuild();
const { run, pending: saving } = useApiAction();

const base = computed(() => `/api/guilds/${guild.value.id}`);
const { data, status, error } = useFetch<SettingsResponse>(() => `${base.value}/settings`, { lazy: true, server: false });
const { data: channels } = useFetch<Channel[]>(() => `${base.value}/channels`, { lazy: true, server: false, default: () => [] });
const { data: roles } = useFetch<Role[]>(() => `${base.value}/roles`, { lazy: true, server: false, default: () => [] });

// form is the settings being edited; saved is what the backend last stored.
const form = ref<Settings | null>(null);
const saved = ref<Settings | null>(null);
watch(
  data,
  (value) => {
    if (value) {
      form.value = { ...value.settings };
      saved.value = { ...value.settings };
    }
  },
  { immediate: true },
);

const changes = computed(() => {
  if (!form.value || !saved.value) {
    return {};
  }
  const diff: Partial<Settings> = {};
  for (const key of Object.keys(form.value) as (keyof Settings)[]) {
    // Lists are new arrays once edited, so compare what is in them.
    if (JSON.stringify(form.value[key]) !== JSON.stringify(saved.value[key])) {
      (diff as Record<string, unknown>)[key] = form.value[key];
    }
  }
  return diff;
});
const dirty = computed(() => Object.keys(changes.value).length > 0);

async function save() {
  const result = await run(() => $fetch<SettingsResponse>(`${base.value}/settings`, { method: "PATCH", body: changes.value }), "Settings saved");
  if (result) {
    data.value = result;
  }
}

function reset() {
  if (saved.value) {
    form.value = { ...saved.value };
  }
}

const membersIntent = computed(() => data.value?.members_intent ?? true);

const sponsorBlockItems = computed(() =>
  (data.value?.sponsorblock_categories ?? []).map((c) => ({ label: c.label, value: c.category, description: c.description })),
);

const joinPlaceholders = [
  { key: "user", description: "Mentions the member", example: "@Kitty" },
  { key: "user_tag", description: "The member's tag", example: "kitty" },
  { key: "user_name", description: "The member's name", example: "kitty" },
  { key: "random_join_message", description: "One of KittyBot's join messages", example: "A wild @Kitty appeared." },
];
const leavePlaceholders = [
  { key: "user", description: "Mentions the member", example: "@Kitty" },
  { key: "user_tag", description: "The member's tag", example: "kitty" },
  { key: "user_name", description: "The member's name", example: "kitty" },
  { key: "random_leave_message", description: "One of KittyBot's leave messages", example: "@Kitty(kitty) sprinted away!" },
];
</script>

<template>
  <div>
    <div class="mb-6 flex items-center justify-between gap-3">
      <h1 class="text-2xl font-semibold">Settings</h1>
      <div class="flex gap-2">
        <UButton v-if="dirty" label="Reset" color="neutral" variant="ghost" :disabled="saving" @click="reset" />
        <UButton label="Save" icon="i-lucide-save" :disabled="!dirty" :loading="saving" @click="save" />
      </div>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' || !form" class="space-y-4">
      <USkeleton v-for="i in 3" :key="i" class="h-40 w-full" />
    </div>
    <div v-else class="space-y-6">
      <UCard>
        <template #header>
          <h2 class="font-semibold">General</h2>
        </template>
        <div class="space-y-5">
          <UFormField label="DJ role" description="While someone with this role is in the voice channel and DJ mode is on, what others do to the music becomes a proposal a DJ approves. Without one, everyone can control the music.">
            <RoleSelect v-model="form.dj_role_id" :roles="roles" placeholder="No DJ role" />
          </UFormField>
          <USwitch
            v-model="form.dj_mode_enabled"
            :disabled="!form.dj_role_id"
            label="DJ mode"
            description="Needs a DJ role. DJs can also turn it off and on from the player, or with /player dj-mode."
          />
          <USwitch v-model="form.votes_enabled" label="Votes" description="While DJ mode doesn't apply, skipping, stopping, clearing the queue and removing songs someone else queued needs more than half of the listeners to agree once three or more people listen. DJs and admins don't need a vote, and neither does skipping or removing your own songs." />
          <USwitch v-model="form.autoplay_enabled" label="Autoplay" description="When the queue runs out, keep the music going with songs like the last one. Anyone who controls the player can turn it off and on until the music stops, from the player or with /player autoplay." />
          <USwitch v-model="form.voice_status_enabled" label="Voice channel status" description="Show the playing song as the status of the voice channel. KittyBot needs the Set Voice Channel Status permission, and leaves a status someone else set alone." />
          <UFormField label="Music text channels" description="Music commands, buttons and menus only work in these channels, voice channel chats included. Without any, they work everywhere. Members with Manage Server can use them anywhere.">
            <ChannelMultiSelect v-model="form.music_text_channel_ids" :channels="channels" placeholder="Every channel" />
          </UFormField>
          <UFormField label="Music voice channels" description="KittyBot only joins these voice channels to play music. Without any, it joins every voice channel. This applies to everyone, and doesn't cut off music that already plays elsewhere.">
            <ChannelMultiSelect v-model="form.music_voice_channel_ids" :channels="channels" :kinds="['voice']" placeholder="Every voice channel" />
          </UFormField>
          <UFormField label="SponsorBlock" description="Skips these parts of YouTube videos, as SponsorBlock users marked them. Changes apply from the next song on.">
            <USelectMenu v-model="form.sponsorblock_categories" :items="sponsorBlockItems" value-key="value" multiple placeholder="Skips nothing" class="w-full" />
          </UFormField>
        </div>
      </UCard>

      <UCard>
        <template #header>
          <h2 class="font-semibold">Members</h2>
        </template>
        <UAlert
          v-if="!membersIntent"
          class="mb-5"
          color="warning"
          variant="subtle"
          icon="i-lucide-triangle-alert"
          title="Not working yet"
          description="Join and leave messages and the role saver need Discord to grant KittyBot the Server Members intent. You can set them up already; they start working once it does."
        />
        <div class="space-y-5">
          <UFormField label="Announcement channel" description="Where join and leave messages are posted.">
            <ChannelSelect v-model="form.announcement_channel_id" :channels="channels" kind="text" placeholder="No channel" />
          </UFormField>

          <USwitch v-model="form.join_messages_enabled" label="Join messages" description="Post a message when someone joins." />
          <UFormField v-if="form.join_messages_enabled" label="Join message">
            <MessageEditor v-model="form.join_message" :placeholders="joinPlaceholders" />
          </UFormField>

          <USwitch v-model="form.leave_messages_enabled" label="Leave messages" description="Post a message when someone leaves." />
          <UFormField v-if="form.leave_messages_enabled" label="Leave message">
            <MessageEditor v-model="form.leave_message" :placeholders="leavePlaceholders" />
          </UFormField>

          <USwitch v-model="form.role_saver_enabled" label="Role saver" description="Give members their roles back when they leave and join again. KittyBot needs Manage Roles and a role above theirs." />
        </div>
      </UCard>

      <UCard>
        <template #header>
          <h2 class="font-semibold">Moderation</h2>
        </template>
        <UFormField label="Moderation log channel" description="Where reports and AutoMod hits are posted for moderators. Reports are off without one.">
          <ChannelSelect v-model="form.moderation_log_channel_id" :channels="channels" kind="text" placeholder="Reports off" />
        </UFormField>
      </UCard>

      <div v-if="dirty" class="sticky bottom-4 flex justify-end">
        <div class="flex items-center gap-3 rounded-lg border border-default bg-elevated px-4 py-2 shadow-lg">
          <span class="text-sm text-muted">You have unsaved changes</span>
          <UButton label="Reset" color="neutral" variant="ghost" size="sm" :disabled="saving" @click="reset" />
          <UButton label="Save" size="sm" :loading="saving" @click="save" />
        </div>
      </div>
    </div>
  </div>
</template>
