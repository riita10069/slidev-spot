<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'

// A deck's own SPA, framed at 16:9. The decks origin serves it apart from
// the app, so the sandbox keeps its scripts and its own origin (Slidev
// needs both) and nothing more: no top navigation, popups or forms. Focus
// moves into the frame once it loads, so the arrow keys, Space and Page
// Up/Down turn the slides straight away. The heading slot (the deck's
// title) shares the row above the stage with the actions slot (Share, for
// the deck's owner) and the Full screen button, so the stage gets the rest
// of the screen's height. The notice slot (above the title row) and the
// below slot (under the key hint) are as wide as the stage, so a page's
// notice and lists line up with the deck.
defineProps<{ src: string; title: string }>()
const { t } = useI18n()

const frame = ref<HTMLIFrameElement>()

function focusFrame() {
  frame.value?.focus()
}

async function fullScreen() {
  try {
    await frame.value?.requestFullscreen()
  } catch {
    // Refused (not allowed here, or no full screen at all): the deck stays
    // framed.
    return
  }
  focusFrame()
}
</script>

<template>
  <div class="deck-frame">
    <div v-if="$slots.notice" class="notice"><slot name="notice" /></div>
    <div class="top">
      <div class="heading"><slot name="heading" /></div>
      <div class="actions">
        <slot name="actions" />
        <AppButton class="full-screen" @click="fullScreen">
          <svg class="icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
            <path d="M3 7.5V3h4.5M12.5 3H17v4.5M17 12.5V17h-4.5M7.5 17H3v-4.5" />
          </svg>
          {{ t('deck.fullscreen') }}
        </AppButton>
      </div>
    </div>
    <div class="stage">
      <iframe
        ref="frame"
        class="frame"
        :src="src"
        :title="title"
        sandbox="allow-scripts allow-same-origin"
        allow="fullscreen; screen-wake-lock"
        @load="focusFrame"
      />
    </div>
    <p class="keys">{{ t('deck.keys') }}</p>
    <div v-if="$slots.below" class="below"><slot name="below" /></div>
  </div>
</template>

<style scoped>
.deck-frame {
  /* 17rem: the app's header, the back link, the row of the title and the
     Full screen button (one line of title), and a margin below, so the whole
     stage is in view on a laptop; the key hint and the tags may sit below
     the fold. A title of two lines pushes the stage's bottom edge down by a
     line. */
  --stage-width: min(100%, max(20rem, calc((100dvh - 17rem) * 16 / 9)));
  display: flex;
  flex-direction: column;
  /* On the page's left edge, under the deck's title and the back link. */
  align-items: flex-start;
  gap: var(--space-4);
}
/* As wide as fits without the page scrolling on a laptop screen: when the
   page scrolls, Space and Page Down in the deck scroll it too. */
.stage {
  width: var(--stage-width);
  aspect-ratio: 16 / 9;
  overflow: hidden;
  border-radius: var(--radius-md);
  background: #000;
  /* A shadow, not a border, so the frame itself stays exactly 16:9. */
  box-shadow:
    0 0 0 1px var(--color-border),
    var(--shadow-raised);
}
.frame {
  display: block;
  width: 100%;
  height: 100%;
  border: 0;
}
.top {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3) var(--space-5);
  width: var(--stage-width);
}
.heading {
  flex: 1 1 16rem;
  min-width: 0;
}
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-3);
}
.notice,
.below {
  width: var(--stage-width);
}
/* No gap above the below slot: its content sets its own space under the key
   hint, as it would right after the frame, and an empty slot adds none. */
.below {
  margin-top: calc(-1 * var(--space-4));
}
.keys {
  width: var(--stage-width);
  color: var(--color-text-subtle);
  font-size: var(--text-sm);
  line-height: 1.5;
}
.icon {
  width: 1.25rem;
  height: 1.25rem;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.75;
  stroke-linecap: round;
  stroke-linejoin: round;
}
</style>
