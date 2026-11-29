import { ref } from 'vue'
import type { Me } from './api/client'

// The signed-in user, as /api/me last answered; null when signed out or not
// loaded yet. The router guard fills it before any signed-in page shows.
export const currentUser = ref<Me | null>(null)

// The one page a signed-out visitor can open; the server gate sends every
// other page here.
export const signInPath = '/signin'
