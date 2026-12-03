import { watch } from 'vue'
import { api } from './api/client'

// useViewRecording records one opening of a deck for each view key that
// key() names: once the page has the deck (and with it a fresh frameUrl and
// viewKey), it posts the key. Each load brings a new key, so each load is
// one view; the owner's own visits count too (the stats can leave them
// out). Nothing on the page waits for it, and a failure shows nothing.
//
// A view is an opening only, never the pages turned to inside the frame: a
// built Slidev SPA tells its parent nothing (its embedded control runs only
// on Slidev's dev server), the frame is on another origin, and slidev-spot
// does not change the SPA to make it tell.
export function useViewRecording(key: () => string | undefined) {
  watch(
    key,
    (k) => {
      if (k) api.recordView(k)
    },
    { immediate: true },
  )
}
