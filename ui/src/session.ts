import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, ApiError, type Me } from './api/client'

// The signed-in user, as /api/me last answered; null when signed out or not
// loaded yet. The router guard fills it before any signed-in page shows.
export const currentUser = ref<Me | null>(null)

// The one page a signed-out visitor can open; the server gate sends every
// other page here.
export const signInPath = '/signin'

// useSignOut is the header's sign-out, the same on every signed-in page.
export function useSignOut() {
  const router = useRouter()
  const signingOut = ref(false)
  const signOutFailed = ref(false)

  async function signOut() {
    signingOut.value = true
    signOutFailed.value = false
    try {
      await api.signOut()
    } catch (err) {
      // A 401 means the session is already gone; anything else leaves it
      // open, so stay and say so.
      if (!(err instanceof ApiError && err.status === 401)) {
        signingOut.value = false
        signOutFailed.value = true
        return
      }
    }
    currentUser.value = null
    await router.replace(signInPath)
  }

  return { signingOut, signOutFailed, signOut }
}
