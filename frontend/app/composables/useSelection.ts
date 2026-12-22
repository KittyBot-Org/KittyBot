import type { Track } from "~/utils/types";

// useSelection keeps track of selected rows of a track list by index. Shift-click selects everything from the last
// clicked row. The list changes under it (songs end, others queue them), so the selection is dropped whenever the
// songs in the list change, but not when the same songs come back in a new snapshot.
export function useSelection(list: () => Track[]) {
  const selected = ref<number[]>([]);
  let anchor: number | null = null;

  watch(
    () => list().map((track) => track.encoded ?? track.title).join("\n"),
    () => clear(),
  );

  function clear() {
    selected.value = [];
    anchor = null;
  }

  function isSelected(index: number) {
    return selected.value.includes(index);
  }

  function toggle(index: number, event?: MouseEvent) {
    if (event?.shiftKey && anchor !== null) {
      const [from, to] = anchor < index ? [anchor, index] : [index, anchor];
      const range = Array.from({ length: to - from + 1 }, (_, i) => from + i);
      selected.value = [...new Set([...selected.value, ...range])].sort((a, b) => a - b);
    } else if (isSelected(index)) {
      selected.value = selected.value.filter((item) => item !== index);
    } else {
      selected.value = [...selected.value, index].sort((a, b) => a - b);
    }
    anchor = index;
  }

  function selectAll() {
    selected.value = list().map((_, index) => index);
  }

  const count = computed(() => selected.value.length);
  const total = computed(() => list().length);
  const allSelected = computed(() => count.value > 0 && count.value === list().length);
  const tracks = computed(() => selected.value.map((index) => list()[index]).filter((track): track is Track => !!track));

  return { selected, count, total, allSelected, tracks, isSelected, toggle, selectAll, clear };
}

export type Selection = ReturnType<typeof useSelection>;
