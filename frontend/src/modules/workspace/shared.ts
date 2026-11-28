import { useEffect, useState } from 'react'
import { api } from '../../api'
import type { Tone } from '../../components/ui'

export interface Person {
  id: number
  name: string
}

export interface Task {
  id: number
  title: string
  description: string
  status: 'pendente' | 'em_andamento' | 'concluida'
  priority: 'baixa' | 'media' | 'alta'
  due_at: string | null
  created_by: number
  created_name: string
  assignee_id: number | null
  assignee_name: string
  completed_at: string | null
  created_at: string
  updated_at: string
  comments: number
  ticket_number: number | null
  can_edit: boolean
}

export interface Ticket {
  id: number
  number: number
  kind: 'problema' | 'plano' | 'monitor'
  requester_name: string
  title: string
  description: string
  priority: Task['priority']
  status: 'aberto' | 'resgatado' | 'descartado'
  task_id: number | null
  task_status: string
  handled_by: string
  handled_at: string | null
  discard_reason: string
  created_at: string
}

export const PRIORITY: Record<Task['priority'], [string, Tone]> = {
  alta: ['Alta', 'danger'],
  media: ['Média', 'warn'],
  baixa: ['Baixa', 'muted'],
}

export const STATUS: Record<Task['status'], [string, Tone]> = {
  pendente: ['Pendente', 'muted'],
  em_andamento: ['Em andamento', 'info'],
  concluida: ['Concluída', 'ok'],
}

/** Pessoas do setor em vista (responsáveis, participantes). */
export function useSectorPeople() {
  const [people, setPeople] = useState<Person[]>([])
  useEffect(() => {
    api.get<Person[]>('/workspace/pessoas').then(setPeople).catch(() => {})
  }, [])
  return people
}

/** Converte "AAAA-MM-DDTHH:mm" (input local) para ISO com fuso. */
export const localToISO = (v: string) => (v ? new Date(v).toISOString() : '')

/** ISO → valor de <input type="datetime-local">. */
export function isoToLocal(iso: string | null) {
  if (!iso) return ''
  const d = new Date(iso)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

export const ymd = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

export const fmtDay = (s: string) => {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y, m - 1, d).toLocaleDateString('pt-BR', { weekday: 'short', day: '2-digit', month: '2-digit' })
}

/** Gera e baixa um CSV (Excel abre com acentos por causa do BOM). */
export function downloadCSV(name: string, rows: (string | number)[][]) {
  const esc = (v: string | number) => {
    const s = String(v ?? '')
    return /[";\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const body = '﻿' + rows.map((r) => r.map(esc).join(';')).join('\n')
  const url = URL.createObjectURL(new Blob([body], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = name
  a.click()
  URL.revokeObjectURL(url)
}
