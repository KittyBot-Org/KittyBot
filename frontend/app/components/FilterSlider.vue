<script setup lang="ts">
// FilterSlider sets a filter's value, roughly with the slider or exactly in the field. Some values need small steps at
// one end and big ones at the other: "log" has 1 in the middle of 0.2 and 5, "power" spreads out what is close to 0.
const props = withDefaults(defineProps<{ label: string; min: number; max: number; step: number; curve?: "linear" | "log" | "power"; disabled?: boolean }>(), { curve: "linear" });
const value = defineModel<number>({ required: true });

const steps = 1000;
const round = (number: number) => Math.round(Math.min(Math.max(number, props.min), props.max) / props.step) * props.step;
// Adding up steps leaves things like 0.30000000000000004.
const tidy = (number: number) => Math.round(number * 1000) / 1000;

function valueAt(position: number) {
  const part = position / steps;
  if (props.curve === "log") return tidy(round(props.min * (props.max / props.min) ** part));
  if (props.curve === "power") return tidy(round(props.max * part ** 3));
  return tidy(round(props.min + (props.max - props.min) * part));
}

function positionOf(number: number) {
  const limited = Math.min(Math.max(number, props.min), props.max);
  if (props.curve === "log") return (Math.log(limited / props.min) / Math.log(props.max / props.min)) * steps;
  if (props.curve === "power") return Math.cbrt(limited / props.max) * steps;
  return ((limited - props.min) / (props.max - props.min)) * steps;
}

// The slider keeps its own position: one step of it can be too small to change the value.
const position = ref(positionOf(value.value));
watch(value, (number) => {
  if (valueAt(position.value) !== number) position.value = positionOf(number);
});

function slide(to: number | undefined) {
  if (to === undefined) return;
  position.value = to;
  value.value = valueAt(to);
}
</script>

<template>
  <div>
    <div class="mb-1 flex items-center justify-between gap-2 text-sm">
      <span>{{ label }}</span>
      <UInputNumber
        :model-value="value"
        :min="min"
        :max="max"
        :step="step"
        :step-snapping="false"
        :format-options="{ maximumFractionDigits: 3 }"
        :increment="false"
        :decrement="false"
        size="xs"
        class="w-16"
        :disabled="disabled"
        :aria-label="`${label}, exact value`"
        @update:model-value="(number) => typeof number === 'number' && (value = number)"
      />
    </div>
    <USlider :model-value="position" :min="0" :max="steps" :step="5" size="sm" :disabled="disabled" :aria-label="label" @update:model-value="slide" />
  </div>
</template>
