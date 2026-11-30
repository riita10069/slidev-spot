<script setup lang="ts">
import { ref } from 'vue'
import { useI18n } from '../../i18n'
import AppButton from '../atoms/AppButton.vue'

// A deck's own SPA, framed at 16:9. The decks origin serves it apart from
// the app, so the sandbox keeps its scripts and its own origin (Slidev
// needs both) and nothing more: no top navigation, popups or forms. Focus
// moves into the frame once it loads, so the arrow keys, Space and Page
// Up/Down turn the slides straight away.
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
    <div class="bar">
      <p class="keys">{{ t('deck.keys') }}</p>
      <AppButton class="full-screen" @click="fullScreen">
        <svg class="icon" viewBox="0 0 20 20" aria-hidden="true" focusable="false">
          <path d="M3 7.5V3h4.5M12.5 3H17v4.5M17 12.5V17h-4.5M7.5 17H3v-4.5" />
        </svg>
        {{ t('deck.fullscreen') }}
      </AppButton>
    </div>
  </div>
</template>

<style scoped>
.deck-frame {
  /* 24rem: the header, the back link, the title, the deck's tags and the
     bar below the stage, so the Full screen button stays in view. */
  --stage-width: min(100%, max(20rem, calc((100dvh - 24rem) * 16 / 9)));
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
.bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-3) var(--space-5);
  width: var(--stage-width);
}
.keys {
  flex: 1 1 16rem;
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
