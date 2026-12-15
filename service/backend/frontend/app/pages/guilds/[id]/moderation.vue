<script setup lang="ts">
import type { DropdownMenuItem } from "@nuxt/ui";
import type { Channel, ModerationAction, Report, Reports, SettingsResponse } from "~/utils/types";

const guild = useGuild();
const route = useRoute();
const router = useRouter();
const { run, pending } = useApiAction();

const base = computed(() => `/api/guilds/${guild.value.id}`);
const page = ref(1);
// userFilter shows only the reports about one member, from ?user=.
const userFilter = computed(() => (route.query.user as string | undefined) ?? "");
const query = computed(() => ({ page: page.value - 1, user: userFilter.value || undefined }));
const { data, status, error, refresh } = useFetch<Reports>(() => `${base.value}/reports`, { query, lazy: true, server: false, watch: [query] });
const isAdmin = computed(() => accessAtLeast(guild.value.access, "admin"));
const { data: channels } = useFetch<Channel[]>(() => `${base.value}/channels`, { lazy: true, server: false, default: () => [] });

// A report linked from its log message in Discord is highlighted.
const highlighted = computed(() => Number(route.query.report) || 0);

const logChannel = ref<string | null>(null);
async function saveLogChannel() {
  const result = await run(() => $fetch<SettingsResponse>(`${base.value}/settings`, { method: "PATCH", body: { moderation_log_channel_id: logChannel.value } }), "Moderation log channel saved");
  if (result) {
    await refresh();
  }
}

function filterUser(userID: string) {
  page.value = 1;
  router.replace({ query: { ...route.query, user: userID, report: undefined } });
}
function clearFilter() {
  page.value = 1;
  router.replace({ query: { ...route.query, user: undefined } });
}

function replace(report: Report) {
  if (data.value) {
    data.value = { ...data.value, reports: data.value.reports.map((existing) => (existing.id === report.id ? report : existing)) };
  }
}

async function confirm(report: Report) {
  const result = await run(() => $fetch<Report>(`${base.value}/reports/${report.id}/confirm`, { method: "POST" }), `Confirmed report #${report.id}`);
  if (result) {
    replace(result);
  }
}

const deleting = ref<Report | null>(null);
async function deleteReport() {
  const report = deleting.value;
  if (!report) {
    return;
  }
  const done = await run(() => $fetch(`${base.value}/reports/${report.id}`, { method: "DELETE" }).then(() => true), `Deleted report #${report.id}`);
  if (done) {
    deleting.value = null;
    await refresh();
  }
}

const sourceLabels: Record<Report["source"], { label: string; icon: string }> = {
  message: { label: "Message report", icon: "i-lucide-message-square-warning" },
  user: { label: "Member report", icon: "i-lucide-user-x" },
  automod: { label: "AutoMod", icon: "i-lucide-bot" },
};

// The action dialog asks for a reason, and how long for timeouts and bans.
const acting = ref<{ report: Report; action: ModerationAction } | null>(null);
const reason = ref("");
const duration = ref(3600);
const deleteMessages = ref(0);
const actionLabels: Record<ModerationAction, string> = {
  "delete-message": "Delete message",
  timeout: "Time out",
  kick: "Kick",
  ban: "Ban",
};
const timeoutOptions = [
  { label: "1 minute", value: 60 },
  { label: "5 minutes", value: 300 },
  { label: "10 minutes", value: 600 },
  { label: "1 hour", value: 3600 },
  { label: "1 day", value: 86400 },
  { label: "1 week", value: 604800 },
  { label: "28 days", value: 2419200 },
];
const deleteMessageOptions = [
  { label: "Don't delete any", value: 0 },
  { label: "Last hour", value: 3600 },
  { label: "Last 6 hours", value: 21600 },
  { label: "Last 24 hours", value: 86400 },
  { label: "Last 3 days", value: 259200 },
  { label: "Last 7 days", value: 604800 },
];

function openAction(report: Report, action: ModerationAction) {
  acting.value = { report, action };
  reason.value = "";
  duration.value = 3600;
  deleteMessages.value = 0;
}

async function act() {
  const current = acting.value;
  if (!current) {
    return;
  }
  const result = await run(
    () =>
      $fetch<Report>(`${base.value}/reports/${current.report.id}/actions`, {
        method: "POST",
        body: { action: current.action, reason: reason.value, duration: duration.value, delete_messages: deleteMessages.value },
      }),
    `${actionLabels[current.action]}: done`,
  );
  if (result) {
    replace(result);
    acting.value = null;
  }
}

function actionItems(report: Report): DropdownMenuItem[] {
  const permissions = guild.value.permissions;
  const items: DropdownMenuItem[] = [];
  if (report.message_id && permissions.messages) {
    items.push({ label: "Delete message", icon: "i-lucide-message-square-x", onSelect: () => openAction(report, "delete-message") });
  }
  if (permissions.timeout) {
    items.push({ label: "Time out", icon: "i-lucide-clock", onSelect: () => openAction(report, "timeout") });
  }
  if (permissions.kick) {
    items.push({ label: "Kick", icon: "i-lucide-door-open", onSelect: () => openAction(report, "kick") });
  }
  if (permissions.ban) {
    items.push({ label: "Ban", icon: "i-lucide-hammer", color: "error", onSelect: () => openAction(report, "ban") });
  }
  return items;
}
</script>

<template>
  <div>
    <div class="mb-6">
      <h1 class="text-2xl font-semibold">Moderation</h1>
      <p class="text-sm text-muted">Reports members file with "Report message", "Report user" and <code>/report</code>, and AutoMod hits.</p>
    </div>

    <UAlert v-if="error" color="error" variant="subtle" icon="i-lucide-circle-alert" :title="errorMessage(error)" />
    <div v-else-if="status === 'pending' && !data" class="space-y-3">
      <USkeleton v-for="i in 3" :key="i" class="h-32 w-full" />
    </div>
    <template v-else-if="data">
      <UCard v-if="!data.log_channel_id" class="mb-6">
        <div class="flex flex-col gap-3">
          <div class="flex items-start gap-3">
            <UIcon name="i-lucide-triangle-alert" class="mt-0.5 size-5 shrink-0 text-warning" />
            <div>
              <p class="font-medium">Reports are off</p>
              <p class="text-sm text-muted">Reports need a channel to post to, where moderators see them.{{ isAdmin ? "" : " Ask an admin to pick one." }}</p>
            </div>
          </div>
          <div v-if="isAdmin" class="flex flex-col gap-2 sm:flex-row">
            <ChannelSelect v-model="logChannel" :channels="channels" kind="text" placeholder="Pick a channel" class="sm:w-72" />
            <UButton label="Turn on reports" :disabled="!logChannel" :loading="pending" @click="saveLogChannel" />
          </div>
        </div>
      </UCard>

      <div v-if="userFilter" class="mb-4 flex items-center gap-2">
        <UBadge color="neutral" variant="subtle" size="lg" :label="`Only reports about ${data.reports[0]?.user.name ?? userFilter}`" />
        <UButton size="xs" color="neutral" variant="ghost" icon="i-lucide-x" label="Show all" @click="clearFilter" />
      </div>

      <div v-if="!data.reports.length" class="rounded-lg border border-dashed border-default p-10 text-center text-muted">No reports. All quiet.</div>

      <div class="space-y-3">
        <UCard v-for="report in data.reports" :key="report.id" variant="subtle" :class="report.id === highlighted ? 'ring-2 ring-primary' : ''">
          <div class="flex flex-col gap-4 sm:flex-row">
            <div class="min-w-0 flex-1 space-y-2">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-sm text-dimmed">#{{ report.id }}</span>
                <UBadge :label="report.confirmed ? 'Confirmed' : 'Open'" :color="report.confirmed ? 'error' : 'warning'" variant="subtle" size="sm" />
                <UBadge :label="sourceLabels[report.source].label" :icon="sourceLabels[report.source].icon" color="neutral" variant="soft" size="sm" />
                <span class="text-xs text-dimmed">{{ formatDate(report.created_at) }}</span>
              </div>
              <button class="flex items-center gap-2 text-left hover:underline" @click="filterUser(report.user.id)">
                <UAvatar :src="report.user.avatar_url" size="sm" />
                <span class="font-semibold">{{ report.user.name }}</span>
                <span class="text-sm text-dimmed">@{{ report.user.username }}</span>
              </button>
              <p v-if="report.description" class="whitespace-pre-wrap break-words text-sm">{{ report.description }}</p>
              <p class="text-xs text-dimmed">
                {{ report.reporter ? `Reported by ${report.reporter.name}` : "Filed by AutoMod" }}
                <template v-if="report.message_url"> · <a :href="report.message_url" target="_blank" rel="noopener" class="text-primary hover:underline">Jump to message</a></template>
                <template v-if="report.log_url"> · <a :href="report.log_url" target="_blank" rel="noopener" class="text-primary hover:underline">Log message</a></template>
              </p>
              <ul v-if="report.actions.length" class="space-y-1 border-l-2 border-default pl-3 text-sm">
                <li v-for="(action, i) in report.actions" :key="i">
                  <span class="font-medium">{{ action.action }}</span>
                  <span class="text-muted"> by {{ action.moderator.name }}</span>
                  <span v-if="action.reason" class="text-muted">: {{ action.reason }}</span>
                  <span class="text-xs text-dimmed"> · {{ formatDate(action.created_at) }}</span>
                </li>
              </ul>
            </div>
            <div class="flex shrink-0 flex-wrap items-start gap-1 sm:flex-col sm:items-stretch">
              <UButton v-if="!report.confirmed" size="sm" icon="i-lucide-check" label="Confirm" color="neutral" variant="subtle" :disabled="pending" @click="confirm(report)" />
              <UDropdownMenu v-if="actionItems(report).length" :items="actionItems(report)">
                <UButton size="sm" icon="i-lucide-gavel" label="Act" trailing-icon="i-lucide-chevron-down" color="neutral" variant="subtle" />
              </UDropdownMenu>
              <UButton size="sm" icon="i-lucide-trash-2" label="Delete" color="error" variant="ghost" @click="deleting = report" />
            </div>
          </div>
        </UCard>
      </div>

      <div v-if="data.total > data.page_size" class="mt-6 flex justify-center">
        <UPagination v-model:page="page" :total="data.total" :items-per-page="data.page_size" />
      </div>
    </template>

    <UModal :open="!!acting" :title="acting ? `${actionLabels[acting.action]} ${acting.report.user.name}` : ''" @update:open="(open) => !open && (acting = null)">
      <template #body>
        <div v-if="acting" class="space-y-4">
          <UFormField v-if="acting.action === 'timeout'" label="Duration">
            <USelect v-model="duration" :items="timeoutOptions" class="w-full" />
          </UFormField>
          <UFormField v-if="acting.action === 'ban'" label="Delete their messages from">
            <USelect v-model="deleteMessages" :items="deleteMessageOptions" class="w-full" />
          </UFormField>
          <UFormField label="Reason" description="Shows in the audit log and the report." :hint="`${reason.length}/400`">
            <UTextarea v-model="reason" class="w-full" :rows="2" autoresize :maxlength="400" />
          </UFormField>
        </div>
      </template>
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="acting = null" />
          <UButton v-if="acting" :label="actionLabels[acting.action]" :color="acting.action === 'ban' || acting.action === 'kick' ? 'error' : 'primary'" :loading="pending" @click="act" />
        </div>
      </template>
    </UModal>

    <UModal :open="!!deleting" :title="`Delete report #${deleting?.id}?`" description="This deletes the report and its log message. It can't be undone." @update:open="(open) => !open && (deleting = null)">
      <template #footer>
        <div class="flex w-full justify-end gap-2">
          <UButton label="Cancel" color="neutral" variant="ghost" @click="deleting = null" />
          <UButton label="Delete" color="error" :loading="pending" @click="deleteReport" />
        </div>
      </template>
    </UModal>
  </div>
</template>
