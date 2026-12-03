import { watch } from 'vue'
import { api } from './api/client'

// useViewRecording records one opening of a deck for each view key that
// view() names: once the page has the deck (and with it a fresh frameUrl
// and viewKey), it posts the key with the page the deck starts at. Each
// load brings a new key, so each load is one view; the owner's own visits
// count too (the stats can leave them out). Nothing on the page waits for
// it, and a failure shows nothing.
//
// Only the starting page is recorded, never a page turned to inside the
// frame: a built Slidev SPA tells its parent nothing. Its embedded control
// (useEmbeddedControl, which posts {target: 'slidev', navState: {no, ...}}
// to window.parent under ?embedded in location.search) runs only on
// Slidev's dev server (__DEV__), and the frame is on another origin, so the
// app cannot read where it is. slidev-spot does not change the SPA to make
// it tell, so the furthest page stays the starting one.
export function useViewRecording(view: () => { key?: string; page: number } | undefined) {
  watch(
    () => view()?.key,
    (key) => {
      const v = view()
      if (key && v) api.recordView(key, v.page)
    },
    { immediate: true },
  )
}
