export type Theme = 'sistema' | 'claro' | 'escuro'

const KEY = 'erp_tema'
const media = matchMedia('(prefers-color-scheme: dark)')

export function getTheme(): Theme {
  const t = localStorage.getItem(KEY)
  return t === 'claro' || t === 'escuro' ? t : 'sistema'
}

function apply() {
  const t = getTheme()
  const dark = t === 'escuro' || (t === 'sistema' && media.matches)
  if (dark) document.documentElement.dataset.theme = 'dark'
  else delete document.documentElement.dataset.theme
  document.querySelector('meta[name=theme-color]')?.setAttribute('content', dark ? '#071431' : '#0a2463')
}

export function setTheme(t: Theme) {
  if (t === 'sistema') localStorage.removeItem(KEY)
  else localStorage.setItem(KEY, t)
  apply()
}

media.addEventListener('change', apply)
apply()
