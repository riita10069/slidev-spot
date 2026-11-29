import {
  createRouter,
  createWebHistory,
  type RouteLocationNormalized,
  type RouterHistory,
} from 'vue-router'
import { api, ApiError, setUnauthenticatedHandler } from './api/client'
import HomePage from './pages/HomePage.vue'
import SignInPage from './pages/SignInPage.vue'
import { currentUser, signInPath } from './session'

declare module 'vue-router' {
  interface RouteMeta {
    // A public page opens signed out and loads no user.
    public?: boolean
    // An admin page sends anyone else home; the server gate does the same.
    admin?: boolean
  }
}

// While the guard asks /api/me, a 401 is its answer, not a reason to start
// another navigation.
let checking = false

// authGuard runs before every navigation. A signed-in page waits for
// /api/me: a 401 sends the visitor to the sign-in page, and other failures
// still show the page, without the user. The sign-in page sends a known
// user home and otherwise calls nothing. An admin page sends a user who is
// not an admin home.
export async function authGuard(to: RouteLocationNormalized) {
  if (to.meta.public) {
    return to.path === signInPath && currentUser.value ? '/' : true
  }
  checking = true
  try {
    currentUser.value = await api.me()
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) {
      currentUser.value = null
      return signInPath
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
    if (!checking && !router.currentRoute.value.meta.public) void router.replace(signInPath)
  })
  return router
}
