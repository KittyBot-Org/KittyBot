<script setup lang="ts">
import type { FilterPreset, Filters, SavedFilters } from "~/utils/types";

// FilterEditor changes how the music sounds. Presets apply right away. The sliders change a draft that is applied with
// a button, since every change interrupts the music for a moment and asks a DJ while DJ mode is active.
const props = defineProps<{ filters: Filters; disabled: boolean }>();
const emit = defineEmits<{ apply: [filters: Filters] }>();
const open = defineModel<boolean>("open", { default: false });

const { data: presets } = useFetch<FilterPreset[]>("/api/filters", { lazy: true, server: false, default: () => [], key: "filter-presets" });

const bands = ["25", "40", "63", "100", "160", "250", "400", "630", "1k", "1.6k", "2.5k", "4k", "6.3k", "10k", "16k"];

// The draft has a value for everything, also for what is off.
interface Draft {
  equalizer: number[];
  speed: number;
  pitch: number;
  rotation: number;
  muffled: number;
  karaoke: boolean;
  distortion: { on: boolean } & NonNullable<Filters["distortion"]>;
  channelMix: NonNullable<Filters["channelMix"]>;
  tremolo: { on: boolean; frequency: number; depth: number };
  vibrato: { on: boolean; frequency: number; depth: number };
}

// Turning distortion on starts as overdrive. Its sine, cosine and tangent are multiplied, so to only hear the sine the
// cosine isn't scaled, which makes it 1, and the tangent is moved from 0 to 1.
const overdrive = { sinOffset: 0, sinScale: 4, cosOffset: 0, cosScale: 0, tanOffset: 1, tanScale: 0, offset: 0, scale: 0.7 };
const distortionValues = [
  { key: "scale", label: "Loudness", offset: false },
  { key: "offset", label: "Shift", offset: true },
  { key: "sinScale", label: "Sine scale", offset: false },
  { key: "sinOffset", label: "Sine offset", offset: true },
  { key: "cosScale", label: "Cosine scale", offset: false },
  { key: "cosOffset", label: "Cosine offset", offset: true },
  { key: "tanScale", label: "Tangent scale", offset: false },
  { key: "tanOffset", label: "Tangent offset", offset: true },
] as const;

const stereo = { leftToLeft: 1, leftToRight: 0, rightToLeft: 0, rightToRight: 1 };
const mixes = [
  { label: "Normal", mix: stereo },
  { label: "Mono", mix: { leftToLeft: 0.5, leftToRight: 0.5, rightToLeft: 0.5, rightToRight: 0.5 } },
  { label: "Swap sides", mix: { leftToLeft: 0, leftToRight: 1, rightToLeft: 1, rightToRight: 0 } },
];
const mixValues = [
  { key: "leftToLeft", label: "Left on the left" },
  { key: "rightToLeft", label: "Right on the left" },
  { key: "leftToRight", label: "Left on the right" },
  { key: "rightToRight", label: "Right on the right" },
] as const;

function draftOf(filters: Filters): Draft {
  const wave = (value?: { frequency: number; depth: number }) => ({ on: !!value, frequency: value?.frequency ?? 4, depth: value?.depth ?? 0.5 });
  return {
    equalizer: bands.map((_, band) => filters.equalizer?.find((item) => item.band === band)?.gain ?? 0),
    speed: filters.timescale?.speed ?? 1,
    pitch: filters.timescale?.pitch ?? 1,
    rotation: filters.rotation?.rotationHz ?? 0,
    muffled: filters.lowPass?.smoothing ?? 1,
    karaoke: !!filters.karaoke,
    tremolo: wave(filters.tremolo),
    vibrato: wave(filters.vibrato),
    distortion: { on: !!filters.distortion, ...(filters.distortion ?? overdrive) },
    channelMix: { ...(filters.channelMix ?? stereo) },
  };
}

function filtersOf(draft: Draft): Filters {
  const { on: tremolo, ...tremoloValues } = draft.tremolo;
  const { on: vibrato, ...vibratoValues } = draft.vibrato;
  const { on: distortion, ...distortionOf } = draft.distortion;
  return {
    equalizer: draft.equalizer.some((gain) => gain !== 0) ? draft.equalizer.map((gain, band) => ({ band, gain })) : undefined,
    timescale: draft.speed !== 1 || draft.pitch !== 1 ? { speed: draft.speed, pitch: draft.pitch, rate: props.filters.timescale?.rate ?? 1 } : undefined,
    rotation: draft.rotation ? { rotationHz: draft.rotation } : undefined,
    lowPass: draft.muffled > 1 ? { smoothing: draft.muffled } : undefined,
    karaoke: draft.karaoke ? (props.filters.karaoke ?? { level: 1, monoLevel: 1, filterBand: 220, filterWidth: 100 }) : undefined,
    tremolo: tremolo ? tremoloValues : undefined,
    vibrato: vibrato ? vibratoValues : undefined,
    distortion: distortion ? distortionOf : undefined,
    channelMix: rounded(draft.channelMix) !== rounded(stereo) ? { ...draft.channelMix } : undefined,
  };
}

// Lavalink keeps gains as 32 bit floats, so 0.2 comes back as 0.20000000298.
const rounded = (value: unknown) => JSON.stringify(value, (_, item) => (typeof item === "number" ? Math.round(item * 1000) / 1000 : item));
const same = (a: Filters, b: Filters) => rounded(draftOf(a)) === rounded(draftOf(b));

const draft = ref(draftOf(props.filters));
const changed = computed(() => rounded(draft.value) !== rounded(draftOf(props.filters)));
const active = computed(() => presets.value.find((preset) => same(preset.filters, props.filters))?.id);
const anything = computed(() => Object.values(props.filters).some(Boolean));

// Follow the player, as someone else may change the filters, but keep what is being edited.
watch(
  () => rounded(props.filters),
  (_, before) => {
    if (rounded(draft.value) === rounded(draftOf(JSON.parse(before)))) draft.value = draftOf(props.filters);
  },
);
watch(open, (value) => value && (draft.value = draftOf(props.filters)));

// Saved presets work in every server. They are only loaded once the editor opens.
const { data: saved, execute: loadSaved } = useFetch<SavedFilters[]>("/api/me/filters", { lazy: true, server: false, immediate: false, default: () => [], key: "saved-filters" });
watch(open, (value) => value && loadSaved());
const activeSaved = computed(() => saved.value.find((preset) => same(preset.filters, props.filters))?.id);

// Saving takes what the sliders are set to, also when it isn't applied yet.
const { run, pending: saving } = useApiAction();
const naming = ref(false);
const name = ref("");
const savable = computed(() => Object.values(filtersOf(draft.value)).some(Boolean));
const replaces = computed(() => saved.value.some((preset) => preset.name === name.value.trim()));

async function save() {
  if (!name.value.trim()) return;
  const result = await run(() => $fetch<SavedFilters>("/api/me/filters", { method: "POST", body: { name: name.value, filters: filtersOf(draft.value) } }));
  if (!result) return;
  naming.value = false;
  name.value = "";
  await loadSaved();
}

async function removeSaved(preset: SavedFilters) {
  if ((await run(() => $fetch(`/api/me/filters/${preset.id}`, { method: "DELETE" }))) !== undefined) await loadSaved();
}

function applyPreset(filters: Filters) {
  draft.value = draftOf(filters);
  emit("apply", filters);
}
</script>

<template>
  <USlideover v-model:open="open" title="Filters" description="Change how the music sounds. It takes a few seconds until you hear it." :ui="{ content: 'max-w-xl' }">
    <template #body>
      <div class="space-y-6">
        <section>
          <h3 class="mb-2 font-medium">Presets</h3>
          <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
            <UButton
              v-for="preset in presets"
              :key="preset.id"
              :color="active === preset.id ? 'primary' : 'neutral'"
              :variant="active === preset.id ? 'solid' : 'subtle'"
              :label="`${preset.emoji} ${preset.name}`"
              :aria-pressed="active === preset.id"
              :disabled="disabled"
              block
              @click="applyPreset(preset.filters)"
            />
          </div>

          <div class="mt-4 mb-2 flex items-center justify-between gap-2">
            <h4 class="text-sm font-medium">Your presets</h4>
            <UButton v-if="!naming" size="xs" color="neutral" variant="ghost" icon="i-lucide-save" label="Save current" :disabled="!savable" @click="naming = true" />
          </div>
          <form v-if="naming" class="mb-2 flex gap-2" @submit.prevent="save">
            <UInput v-model="name" autofocus size="sm" placeholder="Name" aria-label="Name of the preset" :maxlength="50" class="flex-1" />
            <UButton type="submit" size="sm" :label="replaces ? 'Replace' : 'Save'" :loading="saving" :disabled="!name.trim() || !savable" />
            <UButton size="sm" color="neutral" variant="ghost" label="Cancel" @click="naming = false" />
          </form>
          <p v-if="!saved.length && !naming" class="text-sm text-muted">Set the filters how you like them and save them here. They work in every server.</p>
          <ul v-if="saved.length" class="grid grid-cols-2 gap-2 sm:grid-cols-3">
            <li v-for="preset in saved" :key="preset.id" class="flex min-w-0">
              <UButton
                :color="activeSaved === preset.id ? 'primary' : 'neutral'"
                :variant="activeSaved === preset.id ? 'solid' : 'subtle'"
                :label="preset.name"
                :aria-pressed="activeSaved === preset.id"
                :disabled="disabled"
                class="min-w-0 flex-1 justify-center rounded-r-none"
                @click="applyPreset(preset.filters)"
              />
              <UButton color="neutral" variant="subtle" icon="i-lucide-x" :aria-label="`Delete ${preset.name}`" :disabled="saving" class="rounded-l-none" @click="removeSaved(preset)" />
            </li>
          </ul>
        </section>

        <section class="space-y-4">
          <h3 class="font-medium">Sound</h3>
          <FilterSlider v-model="draft.speed" label="Speed" :min="0.2" :max="5" :step="0.05" curve="log" :disabled="disabled" />
          <FilterSlider v-model="draft.pitch" label="Pitch" :min="0.2" :max="5" :step="0.05" curve="log" :disabled="disabled" />
          <FilterSlider v-model="draft.rotation" label="Rotations per second" :min="0" :max="20" :step="0.05" curve="power" :disabled="disabled" />
          <FilterSlider v-model="draft.muffled" label="Muffled" :min="1" :max="100" :step="1" :disabled="disabled" />
        </section>

        <section>
          <div class="mb-3 flex items-center justify-between">
            <h3 class="font-medium">Equalizer</h3>
            <UButton size="xs" color="neutral" variant="ghost" label="Flat" :disabled="disabled || draft.equalizer.every((gain) => gain === 0)" @click="draft.equalizer = bands.map(() => 0)" />
          </div>
          <div class="flex justify-between gap-1">
            <div v-for="(band, index) in bands" :key="band" class="flex min-w-0 flex-1 flex-col items-center gap-2">
              <USlider v-model="draft.equalizer[index]" orientation="vertical" :min="-0.25" :max="1" :step="0.05" size="xs" class="h-28" :disabled="disabled" :aria-label="`${band} hertz`" />
              <span class="text-[10px] text-dimmed">{{ band }}</span>
            </div>
          </div>
        </section>

        <section class="space-y-3">
          <h3 class="font-medium">Effects</h3>
          <USwitch v-model="draft.karaoke" label="Karaoke" description="Takes out most of the vocals" :disabled="disabled" />
          <template v-for="effect in [{ key: 'tremolo', label: 'Tremolo', description: 'The volume wobbles' }, { key: 'vibrato', label: 'Vibrato', description: 'The pitch wobbles' }] as const" :key="effect.key">
            <USwitch v-model="draft[effect.key].on" :label="effect.label" :description="effect.description" :disabled="disabled" />
            <div v-if="draft[effect.key].on" class="grid grid-cols-2 gap-4 pl-11">
              <div>
                <p class="mb-1 text-xs text-muted">How fast</p>
                <USlider v-model="draft[effect.key].frequency" :min="0.5" :max="14" :step="0.5" size="xs" :disabled="disabled" :aria-label="`${effect.label} speed`" />
              </div>
              <div>
                <p class="mb-1 text-xs text-muted">How strong</p>
                <USlider v-model="draft[effect.key].depth" :min="0.05" :max="1" :step="0.05" size="xs" :disabled="disabled" :aria-label="`${effect.label} strength`" />
              </div>
            </div>
          </template>
          <USwitch v-model="draft.distortion.on" label="Distortion" description="Rough and overdriven, can get loud" :disabled="disabled" />
          <div v-if="draft.distortion.on" class="grid grid-cols-2 gap-x-6 gap-y-3 pl-11">
            <FilterSlider
              v-for="item in distortionValues"
              :key="item.key"
              v-model="draft.distortion[item.key]"
              :label="item.label"
              :min="item.offset ? -2 : 0"
              :max="item.offset ? 2 : 10"
              :step="0.05"
              :disabled="disabled"
            />
          </div>
        </section>

        <section>
          <div class="mb-3 flex items-center justify-between gap-2">
            <h3 class="font-medium">Channel mix</h3>
            <div class="flex gap-1">
              <UButton
                v-for="item in mixes"
                :key="item.label"
                size="xs"
                :color="rounded(draft.channelMix) === rounded(item.mix) ? 'primary' : 'neutral'"
                :variant="rounded(draft.channelMix) === rounded(item.mix) ? 'subtle' : 'ghost'"
                :label="item.label"
                :disabled="disabled"
                @click="draft.channelMix = { ...item.mix }"
              />
            </div>
          </div>
          <div class="grid grid-cols-2 gap-x-6 gap-y-3">
            <FilterSlider v-for="item in mixValues" :key="item.key" v-model="draft.channelMix[item.key]" :label="item.label" :min="0" :max="1" :step="0.05" :disabled="disabled" />
          </div>
        </section>
      </div>
    </template>
    <template #footer>
      <UButton label="Apply" :disabled="disabled || !changed" @click="emit('apply', filtersOf(draft))" />
      <UButton v-if="changed" color="neutral" variant="ghost" label="Undo changes" @click="draft = draftOf(filters)" />
      <UButton class="ml-auto" color="error" variant="subtle" label="Turn all off" :disabled="disabled || !anything" @click="applyPreset({})" />
    </template>
  </USlideover>
</template>
