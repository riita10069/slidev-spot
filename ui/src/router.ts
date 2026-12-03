import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalized,
  type RouterHistory,
} from 'vue-router'
import { api, ApiError, setUnauthenticatedHandler } from './api/client'
import DeckPage from './pages/DeckPage.vue'
import HomePage from './pages/HomePage.vue'
import SignInPage from './pages/SignInPage.vue'
import { afterSignIn, currentUser, signInFor, signInPath } from './session'

declare module 'vue-router' {
  interface RouteMeta {
    // A public page opens signed out and loads no user.
    public?: boolean
    // An admin page sends anyone else home; the server gate does the same.
    admin?: boolean
    // A guest page opens signed out too, without a user; the server serves
    // it signed out only when there is something to show (a public deck),
    // and a later 401 still ends on the sign-in page.
    guest?: boolean
    // A shared page is a share link's deck: the link is the credential, so
    // it opens for anyone and asks for no user at all.
    shared?: boolean
  }
}

// While the guard asks /api/me, a 401 is its answer, not a reason to start
// another navigation.
let checking = false

// authGuard runs before every navigation. A signed-in page waits for
// /api/me: a 401 sends the visitor to the sign-in page, which goes on to
// the page they wanted once they sign in, and other failures
// still show the page, without the user. The sign-in page sends a known
// user on (home, or its next page) and otherwise calls nothing. An admin page sends a user who is
// not an admin home.
export async function authGuard(to: RouteLocationNormalized) {
  if (to.meta.shared) return true
  if (to.meta.public) {
    // The sign-in page is the only public page; the router matches it in
    // any case (/SignIn), so the check does not look at the path.
    return currentUser.value ? afterSignIn(to.query.next) : true
  }
  checking = true
  try {
    currentUser.value = await api.me()
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      currentUser.value = null
      return to.meta.guest ? true : signInFor(to.fullPath)
    }
  } finally {
    checking = false
  }
  if (to.meta.admin && currentUser.value?.role !== 'admin') return '/'
  return true
}

export function createAppRouter(history: RouterHistory = createWebHistory()) {
  const router = createRouter({
    history,
    routes: [
      { path: '/', component: HomePage },
      { path: signInPath, component: SignInPage, meta: { public: true } },
      // Only admins load the admin screen's code.
      { path: '/admin', component: () => import('./pages/AdminPage.vue'), meta: { admin: true } },
      // Any signed-in user's own settings (API tokens).
      { path: '/settings', component: () => import('./pages/SettingsPage.vue') },
      // One deck, framed from the decks origin; signed out for a public deck.
      { path: '/decks/:id', component: DeckPage, props: true, meta: { guest: true } },
<<<<<<< HEAD
      // One version of a deck, with the same page and the same rules.
      { path: '/decks/:id/versions/:version', component: DeckPage, props: true, meta: { guest: true } },
=======
      // The same deck, opened at one of its pages (the server gate lets the
      // same digits through signed out).
      { path: '/decks/:id/:page(\\d+)', component: DeckPage, props: true, meta: { guest: true } },
>>>>>>> origin/main
      // A share link's deck, for anyone who holds the link.
      { path: '/s/:token', component: () => import('./pages/SharedDeckPage.vue'), props: true, meta: { shared: true } },
      // Pages that do not exist (yet) go home; the server has already
      // checked the session for them.
      { path: '/:rest(.*)*', redirect: '/' },
    ],
  })
  router.beforeEach(authGuard)
  // Any call that finds the session gone, on any page, ends on the sign-in
  // page.
  setUnauthenticatedHandler(() => {
    currentUser.value = null
    const here = router.currentRoute.value
    if (!checking && !here.meta.public && !here.meta.shared) void router.replace(signInFor(here.fullPath))
  })
  return router
}
