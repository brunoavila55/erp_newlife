// Utilidades de texto usadas em vários módulos.

const STOP = new Set(['da', 'de', 'do', 'das', 'dos', 'e'])

export const stripAccents = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '')

/** "José da Silva Souza" → "jose.souza" */
export function suggestLogin(name: string) {
  const parts = stripAccents(name)
    .toLowerCase()
    .replace(/[^a-z\s]/g, ' ')
    .split(/\s+/)
    .filter((p) => p && !STOP.has(p))
  if (parts.length === 0) return ''
  if (parts.length === 1) return parts[0]
  return `${parts[0]}.${parts[parts.length - 1]}`
}

/** Senha legível de 10 caracteres, sem caracteres ambíguos (0/O, 1/l/I). */
export function generatePassword(len = 10) {
  const alphabet = 'abcdefghjkmnpqrstuvwxyzABCDEFGHJKMNPQRSTUVWXYZ23456789'
  const bytes = crypto.getRandomValues(new Uint32Array(len))
  return Array.from(bytes, (b) => alphabet[b % alphabet.length]).join('')
}

export const digits = (s: string) => s.replace(/\D/g, '')

/** Formata telefone brasileiro enquanto digita: (55) 99999-0000. Aceita 55 na frente. */
export function formatPhone(v: string) {
  let d = digits(v)
  if (d.length > 11 && d.startsWith('55')) d = d.slice(2)
  d = d.slice(0, 11)
  if (d.length <= 2) return d.length ? `(${d}` : ''
  if (d.length <= 6) return `(${d.slice(0, 2)}) ${d.slice(2)}`
  if (d.length <= 10) return `(${d.slice(0, 2)}) ${d.slice(2, 6)}-${d.slice(6)}`
  return `(${d.slice(0, 2)}) ${d.slice(2, 7)}-${d.slice(7)}`
}

/** Link do WhatsApp Web/app com a mensagem pronta. */
export function waLink(phone: string, text: string) {
  let d = digits(phone)
  if (d.length === 10 || d.length === 11) d = '55' + d
  return `https://wa.me/${d}?text=${encodeURIComponent(text)}`
}

export const dateTime = (iso: string) =>
  new Date(iso).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', year: 'numeric', hour: '2-digit', minute: '2-digit' })

export const dateOnly = (iso: string) => new Date(iso).toLocaleDateString('pt-BR')

/** Há quanto tempo, em dias inteiros. */
export const daysSince = (iso: string) => Math.floor((Date.now() - new Date(iso).getTime()) / 86400000)
