<script setup lang="ts">
import { computed } from 'vue'

// A bar chart with no chart library: one bar per value in the accent
// colour, a scale of 0 to the largest value, and labels under the bars in
// the text greys. The drawing is for the eye only; screen readers get the
// same numbers as a table (caption, then a row per bar with its label and
// value). short is the label under a bar (label when left out); at most
// ticks of them show, evenly spread from the first bar, each with the room
// of as many bars as there are between two of them (a label that would
// run past the last bar is left out). format writes a value (the scale and
// the table).
const props = withDefaults(
  defineProps<{
    caption: string
    labelHeading: string
    valueHeading: string
    bars: { label: string; short?: string; value: number }[]
    ticks?: number
    format?: (n: number) => string
  }>(),
  { ticks: 6, format: (n: number) => String(n) },
)

const top = computed(() => Math.max(1, ...props.bars.map((b) => b.value)))
const step = computed(() => Math.max(1, Math.ceil(props.bars.length / Math.max(1, props.ticks))))
const ticks = computed(() =>
  props.bars.flatMap((b, i) =>
    i % step.value === 0 && (i === 0 || i + step.value <= props.bars.length) ? [{ i, text: b.short ?? b.label }] : [],
  ),
)

function height(value: number): string {
  return `${(Math.max(0, value) / top.value) * 100}%`
}
</script>

<template>
  <div class="bar-chart">
    <table class="visually-hidden">
      <caption>{{ caption }}</caption>
      <thead>
        <tr>
          <th scope="col">{{ labelHeading }}</th>
          <th scope="col">{{ valueHeading }}</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="(b, i) in bars" :key="i">
          <th scope="row">{{ b.label }}</th>
          <td>{{ format(b.value) }}</td>
        </tr>
      </tbody>
    </table>
    <div class="plot" aria-hidden="true">
      <div class="scale">
        <span class="scale-top">{{ format(top) }}</span>
        <span class="scale-zero">{{ format(0) }}</span>
      </div>
      <div class="area" :style="{ '--bars': Math.max(1, bars.length) }">
        <div class="bars">
          <span v-for="(b, i) in bars" :key="i" class="slot" :title="`${b.label}: ${format(b.value)}`">
            <span class="bar" :class="{ zero: b.value <= 0 }" :style="{ height: height(b.value) }" />
          </span>
        </div>
        <div class="ticks">
          <span
            v-for="tick in ticks"
            :key="tick.i"
            class="tick"
            :class="{ centred: step === 1 }"
            :style="{ gridColumn: `${tick.i + 1} / span ${Math.min(step, bars.length - tick.i)}` }"
          >
            {{ tick.text }}
          </span>
        </div>
      </div>
    </div>
  </div>
</template>

<style scoped>
.visually-hidden {
  position: absolute;
  width: 1px;
  height: 1px;
  margin: -1px;
  padding: 0;
  overflow: hidden;
  clip-path: inset(50%);
  white-space: nowrap;
  border: 0;
}
.bar-chart {
  position: relative;
  min-width: 0;
}
.plot {
  display: grid;
  grid-template-columns: auto minmax(0, 1fr);
  gap: var(--space-3);
}
/* The scale stands beside the bars only, not the labels under them. */
.scale {
  display: flex;
  flex-direction: column;
  justify-content: space-between;
  height: 10rem;
  color: var(--color-text-subtle);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  line-height: 1;
  text-align: right;
}
.area {
  display: flex;
  flex-direction: column;
  gap: var(--space-2);
  min-width: 0;
}
.bars {
  display: grid;
  grid-template-columns: repeat(var(--bars), minmax(0, 1fr));
  align-items: end;
  gap: clamp(1px, 0.4vw, 4px);
  height: 10rem;
  border-top: 1px dashed var(--color-border);
  border-bottom: 1px solid var(--color-border-strong);
}
.slot {
  display: flex;
  align-items: flex-end;
  justify-content: center;
  height: 100%;
}
/* A few bars stay bars, not wide blocks. */
.bar {
  width: 100%;
  max-width: 3.5rem;
  min-height: 2px;
  border-radius: 3px 3px 0 0;
  background: var(--color-accent);
  transition: height var(--duration-base) var(--ease-out);
}
.bar.zero {
  min-height: 0;
}
.ticks {
  display: grid;
  grid-template-columns: repeat(var(--bars), minmax(0, 1fr));
  color: var(--color-text-subtle);
  font-size: 0.8125rem;
  font-variant-numeric: tabular-nums;
  line-height: 1.3;
}
.tick {
  min-width: 0;
  white-space: nowrap;
}
.tick.centred {
  text-align: center;
}
</style>
