<script setup lang="ts">
import type { FilterPreset, Filters } from "~/utils/types";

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
  tremolo: { on: boolean; frequency: number; depth: number };
  vibrato: { on: boolean; frequency: number; depth: number };
}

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
  };
}

function filtersOf(draft: Draft): Filters {
  const { on: tremolo, ...tremoloValues } = draft.tremolo;
  const { on: vibrato, ...vibratoValues } = draft.vibrato;
  return {
    equalizer: draft.equalizer.some((gain) => gain !== 0) ? draft.equalizer.map((gain, band) => ({ band, gain })) : undefined,
    timescale: draft.speed !== 1 || draft.pitch !== 1 ? { speed: draft.speed, pitch: draft.pitch, rate: props.filters.timescale?.rate ?? 1 } : undefined,
    rotation: draft.rotation ? { rotationHz: draft.rotation } : undefined,
    lowPass: draft.muffled > 1 ? { smoothing: draft.muffled } : undefined,
    karaoke: draft.karaoke ? (props.filters.karaoke ?? { level: 1, monoLevel: 1, filterBand: 220, filterWidth: 100 }) : undefined,
    tremolo: tremolo ? tremoloValues : undefined,
    vibrato: vibrato ? vibratoValues : undefined,
    distortion: props.filters.distortion,
    channelMix: props.filters.channelMix,
  };
}

// Lavalink keeps gains as 32 bit floats, so 0.2 comes back as 0.20000000298.
const rounded = (value: unknown) => JSON.stringify(value, (_, item) => (typeof item === "number" ? Math.round(item * 1000) / 1000 : item));
const same = (a: Filters, b: Filters) => rounded(draftOf(a)) === rounded(draftOf(b));

const draft = ref(draftOf(props.filters));
const changed = computed(() => rounded(draft.value) !== rounded(draftOf(props.filters)));
const active = computed(() => presets.value.find((preset) => same(preset.filters, props.filters) && !props.filters.distortion && !props.filters.channelMix)?.id);
const anything = computed(() => Object.values(props.filters).some(Boolean));

// Follow the player, as someone else may change the filters, but keep what is being edited.
watch(
  () => rounded(props.filters),
  (_, before) => {
    if (rounded(draft.value) === rounded(draftOf(JSON.parse(before)))) draft.value = draftOf(props.filters);
  },
);
watch(open, (value) => value && (draft.value = draftOf(props.filters)));

function applyPreset(filters: Filters) {
  draft.value = draftOf(filters);
  emit("apply", filters);
}

const times = (value: number) => `${Math.round(value * 100) / 100}×`;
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
        </section>

        <section class="space-y-4">
          <h3 class="font-medium">Sound</h3>
          <div>
            <div class="mb-1 flex justify-between text-sm"><span>Speed</span><span class="tabular-nums text-muted">{{ times(draft.speed) }}</span></div>
            <USlider v-model="draft.speed" :min="0.5" :max="2" :step="0.05" size="sm" :disabled="disabled" aria-label="Speed" />
          </div>
          <div>
            <div class="mb-1 flex justify-between text-sm"><span>Pitch</span><span class="tabular-nums text-muted">{{ times(draft.pitch) }}</span></div>
            <USlider v-model="draft.pitch" :min="0.5" :max="2" :step="0.05" size="sm" :disabled="disabled" aria-label="Pitch" />
          </div>
          <div>
            <div class="mb-1 flex justify-between text-sm"><span>Muffled</span><span class="tabular-nums text-muted">{{ draft.muffled > 1 ? draft.muffled : "off" }}</span></div>
            <USlider v-model="draft.muffled" :min="1" :max="100" :step="1" size="sm" :disabled="disabled" aria-label="Muffled" />
          </div>
          <div>
            <div class="mb-1 flex justify-between text-sm"><span>Rotation</span><span class="tabular-nums text-muted">{{ draft.rotation ? `${draft.rotation} per second` : "off" }}</span></div>
            <USlider v-model="draft.rotation" :min="0" :max="5" :step="1" size="sm" :disabled="disabled" aria-label="Rotation" />
          </div>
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
