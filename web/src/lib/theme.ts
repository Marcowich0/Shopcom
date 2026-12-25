import { useSyncExternalStore } from 'react'

export type ThemeChoice = 'system' | 'light' | 'dark'

// Keep the key and the colours in step with public/theme.js.
const key = 'shopcom.theme'
const colors = { light: '#f3f4f5', dark: '#101214' }

const systemDark = matchMedia('(prefers-color-scheme: dark)')
const listeners = new Set<() => void>()

function choice(): ThemeChoice {
  const saved = localStorage.getItem(key)
  return saved === 'light' || saved === 'dark' ? saved : 'system'
}

function apply() {
  const chosen = choice()
  const theme = chosen === 'system' ? (systemDark.matches ? 'dark' : 'light') : chosen
  document.documentElement.dataset.theme = theme
  document.querySelector('meta[name="theme-color"]')?.setAttribute('content', colors[theme])
  for (const listener of listeners) listener()
}

export function setTheme(next: ThemeChoice) {
  if (next === 'system') localStorage.removeItem(key)
  else localStorage.setItem(key, next)
  apply()
}

export function startTheme() {
  systemDark.addEventListener('change', apply)
  addEventListener('storage', (event) => {
    if (event.key === key) apply()
  })
  apply()
}

export function useThemeChoice(): ThemeChoice {
  return useSyncExternalStore((listener) => {
    listeners.add(listener)
    return () => listeners.delete(listener)
  }, choice)
}
