import { create } from 'zustand'
import axios from 'axios'
import type { Session } from '@supabase/supabase-js'
import { supabase } from '../api/supabase'
import type { User } from '../types'
import { getMe } from '../api/client'

interface AuthState {
  session: Session | null
  user: User | null
  // Why `user` is null after a session exists: 'not_found' means the server
  // confirmed there is no player profile (404); 'unavailable' means the
  // request failed for some other reason (network, timeout, 5xx, ...).
  userError: 'not_found' | 'unavailable' | null
  loading: boolean
  setSession: (session: Session | null) => void
  loadUser: () => Promise<void>
  signIn: (email: string, password: string) => Promise<void>
  signUp: (email: string, password: string) => Promise<void>
  resetPassword: (email: string) => Promise<void>
  signOut: () => Promise<void>
}

export const useAuthStore = create<AuthState>((set, _get) => ({
  session: null,
  user: null,
  userError: null,
  loading: true,

  setSession: (session) => set({ session }),

  loadUser: async () => {
    const isNotFound = (err: unknown) =>
      axios.isAxiosError(err) && err.response?.status === 404

    for (let attempt = 0; attempt < 2; attempt++) {
      try {
        const { data } = await getMe()
        set({ user: data, userError: null, loading: false })
        return
      } catch (err) {
        if (isNotFound(err)) {
          set({ user: null, userError: 'not_found', loading: false })
          return
        }
        // Transient failure: retry once after a short pause.
        if (attempt === 0) await new Promise((r) => setTimeout(r, 1500))
      }
    }
    set({ user: null, userError: 'unavailable', loading: false })
  },

  signIn: async (email: string, password: string) => {
    const { error } = await supabase.auth.signInWithPassword({ email, password })
    if (error) throw error
  },

  signUp: async (email: string, password: string) => {
    const { error } = await supabase.auth.signUp({ email, password })
    if (error) throw error
  },

  resetPassword: async (email: string) => {
    const { error } = await supabase.auth.resetPasswordForEmail(email, {
      redirectTo: `${window.location.origin}/reset-password`,
    })
    if (error) throw error
  },

  signOut: async () => {
    await supabase.auth.signOut()
    set({ session: null, user: null, userError: null })
  },
}))
