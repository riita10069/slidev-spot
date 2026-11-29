import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { api, ApiError, type Me } from './api/client'

// The signed-in user, as /api/me last answered; null when signed out or not
// loaded yet. The router guard fills it before any signed-in page shows.
export const currentUser = ref<Me | null>(null)

// The one page a signed-out visitor can open; the server gate sends every
// other page here.
export const signInPath = '/signin'

// ssoEnabled tells whether the server offers SSO: it marks <html> with
// data-sso="on" when OIDC is set up, so the sign-in page knows without a
// request.
export function ssoEnabled(): boolean {
  return document.documentElement.dataset.sso === 'on'
}

// ssoStartURL is where the SSO button goes: the server's start of the
// sign-in at the identity provider, which comes back to next.
export function ssoStartURL(next: unknown): string {
  return `/auth/oidc/start?next=${encodeURIComponent(afterSignIn(next))}`
}

// afterSignIn is the page to open once signed in: next, the page that sent
// the visitor to sign in (the server gate and the router put it in
// /signin?next=), when it is a path on this app other than the sign-in
// page, and home otherwise. A value like //host or /\host would leave the
// app, so it does not count.
export function afterSignIn(next: unknown): string {
  if (typeof next !== 'string' || !next.startsWith('/') || next.startsWith('//') || next.startsWith('/\\')) {
    return '/'
  }
  // The sign-in page itself (in any case) would leave a signed-in visitor on
  // its form.
  return next.toLowerCase().startsWith(signInPath) ? '/' : next
}

// signInFor is the sign-in page's location for a visitor who wanted the
// page at fullPath.
export function signInFor(fullPath: string) {
  const next = afterSignIn(fullPath)
  return next === '/' ? signInPath : { path: signInPath, query: { next } }
}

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
