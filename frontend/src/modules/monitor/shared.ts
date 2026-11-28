export type State = 'online' | 'offline' | 'latencia' | 'atrasado' | 'manutencao' | 'desligado' | 'pendente'

export interface Equipment {
  id: number
  name: string
  target: string
  manufacturer: string
  model: string
  status: string
  state: State
  degraded: boolean
  latency_ms: number | null
  last_error: string
  checked_at: string | null
  status_since: string
  maintenance_until: string | null
  active: boolean
  archived: boolean
  open_ticket: boolean
  ticket_sector_id: number | null
  interval_s: number
  timeout_s: number
  latency_limit_ms: number
  maps: number[]
}

export interface MonitorMap {
  id: number
  name: string
  description: string
  position: number
  nodes: number
  offline: number
}

export interface Link {
  id: number
  source: number
  target: number
  hierarchy: boolean
}

export interface MapData {
  map: MonitorMap
  nodes: Equipment[]
  links: Link[]
}

export const STATE: Record<State, { label: string; color: string; tone: 'ok' | 'danger' | 'warn' | 'muted' | 'info' }> = {
  online: { label: 'Disponível', color: '#1f9d55', tone: 'ok' },
  offline: { label: 'Fora do ar', color: '#d93025', tone: 'danger' },
  latencia: { label: 'Latência alta', color: '#e0a100', tone: 'warn' },
  atrasado: { label: 'Verificação atrasada', color: '#e0a100', tone: 'warn' },
  manutencao: { label: 'Manutenção', color: '#8a94a3', tone: 'muted' },
  desligado: { label: 'Desligado', color: '#b8c0cc', tone: 'muted' },
  pendente: { label: 'Aguardando verificação', color: '#b8c0cc', tone: 'muted' },
}

/** "há 5 min", "há 2 h". */
export function since(iso: string | null) {
  if (!iso) return '—'
  const s = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000))
  if (s < 60) return `há ${s} s`
  if (s < 3600) return `há ${Math.floor(s / 60)} min`
  if (s < 86400) return `há ${Math.floor(s / 3600)} h`
  return `há ${Math.floor(s / 86400)} d`
}
