<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { api, type DeckStats, type DeckVersion } from '../../api/client'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'
import AppCheckbox from '../atoms/AppCheckbox.vue'
import AppHeading from '../atoms/AppHeading.vue'
import AppSelect from '../atoms/AppSelect.vue'
import FormError from '../atoms/FormError.vue'
import BarChart from '../molecules/BarChart.vue'

// The views of a deck, for its owner: how many times it was opened, the
// opens of each of the last 30 days, and how far the views got (the views
// that reached each page). The owner may count one version (from versions,
// the deck's history) or all, and leave out their own views. It asks the
// API itself, again on every change of the choices, so only mount it for
// the deck's owner: anyone else gets a 404. Days are the viewer's local
// days. A failed load offers a retry; while a new answer is on its way the
// last one stays, dimmed.
const props = defineProps<{ deckId: string; versions: DeckVersion[] }>()
const { locale, t } = useI18n()
const id = useId()

const version = ref('')
const excludeOwn = ref(false)
const state = ref<'loading' | 'ready' | 'failed'>('loading')
const stats = ref<DeckStats | null>(null)

const versionOptions = computed(() => [
  { value: '', label: t('stats.allVersions') },
  ...props.versions.map((v) => ({ value: String(v.version), label: t('deck.version.number', { n: v.version }) })),
])

const numberFormat = new Intl.NumberFormat(locale)
const format = (n: number) => numberFormat.format(n)
const longDay = new Intl.DateTimeFormat(locale, { dateStyle: 'medium' })
const shortDay = new Intl.DateTimeFormat(locale, { month: 'numeric', day: 'numeric' })

// A YYYY-MM-DD day is a local date, not midnight UTC.
function day(date: string): Date | null {
  const m = date.match(/^(\d{4})-(\d{2})-(\d{2})$/)
  return m ? new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3])) : null
}

const dayBars = computed(() =>
  (stats.value?.days ?? []).map(({ date, opens }) => {
    const d = day(date)
    return { label: d ? longDay.format(d) : date, short: d ? shortDay.format(d) : date, value: opens }
  }),
)
const pageBars = computed(() => (stats.value?.pages ?? []).map(({ page, views }) => ({ label: String(page), value: views })))

// Only the newest load may change the panel, when a choice changes while
// one is still in flight.
let loads = 0

async function load() {
  const mine = ++loads
  state.value = 'loading'
  try {
    const got = await api.getDeckStats(props.deckId, {
      version: version.value ? Number(version.value) : undefined,
      excludeOwn: excludeOwn.value,
      tz: -new Date().getTimezoneOffset(),
    })
    if (mine !== loads) return
    stats.value = got
    state.value = 'ready'
  } catch {
    if (mine !== loads) return
    stats.value = null
    state.value = 'failed'
  }
}

watch([() => props.deckId, version, excludeOwn], load, { immediate: true })
</script>

<template>
  <section class="deck-stats" :aria-labelledby="`${id}-title`" :aria-busy="state === 'loading'">
    <AppHeading :id="`${id}-title`" :level="2" size="xl">{{ t('stats.title') }}</AppHeading>
    <div class="filters">
      <div class="field">
        <label :for="`${id}-version`" class="label">{{ t('stats.version') }}</label>
        <AppSelect :id="`${id}-version`" v-model="version" :options="versionOptions" class="version" />
      </div>
      <AppCheckbox :id="`${id}-own`" v-model="excludeOwn" :label="t('stats.excludeOwn')" class="exclude-own" />
    </div>
    <p v-if="state === 'loading' && !stats" class="loading" role="status">{{ t('stats.loading') }}</p>
    <div v-else-if="state === 'failed'" class="failed">
      <FormError>{{ t('stats.failed') }}</FormError>
      <AppButton variant="secondary" class="retry-stats" @click="load">{{ t('deck.retry') }}</AppButton>
    </div>
    <div v-else-if="stats && stats.total === 0" class="empty" :class="{ updating: state === 'loading' }">
      <p class="empty-title">{{ t('stats.empty') }}</p>
      <p class="empty-hint">{{ t('stats.emptyHint') }}</p>
    </div>
    <div v-else-if="stats" class="figures" :class="{ updating: state === 'loading' }">
      <p class="total">
        <span class="total-number">{{ format(stats.total) }}</span>
        <span class="total-label">{{ t('stats.total') }}</span>
      </p>
      <section class="chart days" :aria-labelledby="`${id}-days`">
        <AppHeading :id="`${id}-days`" :level="3" size="lg">{{ t('stats.days.title') }}</AppHeading>
        <BarChart
          :caption="t('stats.days.title')"
          :label-heading="t('stats.days.day')"
          :value-heading="t('stats.days.opens')"
          :bars="dayBars"
          :format="format"
        />
      </section>
      <section v-if="pageBars.length > 0" class="chart pages" :aria-labelledby="`${id}-pages`">
        <AppHeading :id="`${id}-pages`" :level="3" size="lg">{{ t('stats.pages.title') }}</AppHeading>
        <p class="lead">{{ t('stats.pages.lead') }}</p>
        <BarChart
          :caption="t('stats.pages.title')"
          :label-heading="t('stats.pages.page')"
          :value-heading="t('stats.pages.views')"
          :bars="pageBars"
          :ticks="12"
          :format="format"
        />
      </section>
    </div>
  </section>
</template>

<style scoped>
.deck-stats {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
}
.filters {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-end;
  gap: var(--space-3) var(--space-5);
}
.field {
  display: flex;
  flex: 0 1 16rem;
  flex-direction: column;
  gap: var(--space-2);
  min-width: 12rem;
}
.label {
  font-weight: var(--weight-medium);
}
.exclude-own {
  min-height: var(--control-height);
}
.loading {
  color: var(--color-text-subtle);
}
.failed {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-4);
}
.empty,
.figures {
  transition: opacity var(--duration-base) var(--ease-out);
}
.updating {
  opacity: 0.55;
}
.empty {
  padding: var(--space-5);
  border: 1px dashed var(--color-border-strong);
  border-radius: var(--radius-md);
}
.empty-title {
  font-size: var(--text-lg);
  font-weight: var(--weight-medium);
}
.empty-hint {
  margin-top: var(--space-1);
  color: var(--color-text-muted);
}
.figures {
  display: flex;
  flex-direction: column;
  gap: var(--space-6);
}
.total {
  margin-top: var(--space-2);
  display: flex;
  flex-wrap: wrap;
  align-items: baseline;
  gap: var(--space-1) var(--space-3);
}
.total-number {
  font-size: var(--text-3xl);
  font-weight: var(--weight-bold);
  font-variant-numeric: tabular-nums;
  line-height: 1;
}
.total-label {
  color: var(--color-text-muted);
  font-weight: var(--weight-medium);
}
.chart {
  display: flex;
  flex-direction: column;
  gap: var(--space-3);
  padding: var(--space-4) var(--space-5) var(--space-5);
  border: 1px solid var(--color-border);
  border-radius: var(--radius-md);
  background: var(--color-surface);
}
.lead {
  margin-top: calc(-1 * var(--space-2));
  color: var(--color-text-muted);
  font-size: var(--text-sm);
}
</style>
