export const brl = (cents: number) =>
  (cents / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL' })

export const pct = (bp: number) =>
  (bp / 100).toLocaleString('pt-BR', { maximumFractionDigits: 2 }) + '%'

/** "49,90" | "1.234,5" | "49.90" -> centavos; null se inválido. */
export function parseMoney(raw: string): number | null {
  const s = raw.trim().replace(/^R\$\s*/, '')
  if (s === '') return 0
  let normalized = s
  if (s.includes(',')) normalized = s.replace(/\./g, '').replace(',', '.')
  const n = Number(normalized)
  if (!isFinite(n) || n < 0) return null
  return Math.round(n * 100)
}

export const moneyInput = (cents: number) =>
  (cents / 100).toLocaleString('pt-BR', { minimumFractionDigits: 2, maximumFractionDigits: 2 })

/** "12,5" -> 1250 pontos-base */
export function parsePct(raw: string): number | null {
  const s = raw.trim().replace('%', '').replace(',', '.')
  if (s === '') return 0
  const n = Number(s)
  if (!isFinite(n) || n < 0 || n > 100) return null
  return Math.round(n * 100)
}

export const pctInput = (bp: number) => (bp / 100).toLocaleString('pt-BR', { maximumFractionDigits: 2 })

export const dateBR = (iso: string | null | undefined) => {
  if (!iso) return '—'
  if (/^\d{4}-\d{2}-\d{2}$/.test(iso)) return `${iso.slice(8, 10)}/${iso.slice(5, 7)}/${iso.slice(0, 4)}`
  return new Date(iso).toLocaleDateString('pt-BR')
}

export const dateTimeBR = (iso: string | null | undefined) =>
  iso ? new Date(iso).toLocaleString('pt-BR', { dateStyle: 'short', timeStyle: 'short' }) : '—'

export const todayISO = () => {
  const d = new Date()
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

export const STATUS_LABEL: Record<string, string> = {
  rascunho: 'Rascunho',
  enviado: 'Enviado',
  aprovado: 'Aprovado',
  perdido: 'Perdido',
  disponivel: 'Disponível',
  reservado: 'Reservado',
  vendido: 'Vendido',
  inativo: 'Inativo',
  pendente: 'Pendente',
  erro: 'Erro',
}

export const ROLE_LABEL: Record<string, string> = { superadmin: 'Superadmin', admin: 'Admin', usuario: 'Usuário' }

export const KIND_LABEL: Record<string, string> = {
  line: 'Linha telefônica (estoque)',
  quantity: 'Quantidade',
  single: 'Escolha única',
  multi: 'Múltipla escolha',
  boolean: 'Sim / não',
}

export const AUDIENCE_LABEL: Record<string, string> = { ambos: 'PF e PJ', pf: 'Só PF', pj: 'Só PJ' }
