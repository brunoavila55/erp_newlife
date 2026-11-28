import { useCallback, useEffect, useMemo, useState } from 'react'
import { ChevronLeft, ChevronRight, Plus, Repeat } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Field, Modal, PageHeader, Toggle } from '../../components/ui'
import { useSession } from '../../session'
import { isoToLocal, localToISO, useSectorPeople, ymd, type Person } from './shared'

interface CalEvent {
  id: number
  key: string
  title: string
  description: string
  starts_at: string
  ends_at: string
  all_day: boolean
  recurrence: 'nenhuma' | 'semanal' | 'mensal'
  recurrence_until: string | null
  created_name: string
  participants: Person[]
  can_edit: boolean
}

const WEEK = ['dom', 'seg', 'ter', 'qua', 'qui', 'sex', 'sáb']
const time = (iso: string) => new Date(iso).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })

/** Calendário do setor: grade do mês (lista no celular). */
export default function Calendario() {
  const { readOnly } = useSession()
  const people = useSectorPeople()
  const [month, setMonth] = useState(() => {
    const d = new Date()
    return new Date(d.getFullYear(), d.getMonth(), 1)
  })
  const [events, setEvents] = useState<CalEvent[]>([])
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Partial<CalEvent> | null>(null)
  const [view, setView] = useState<CalEvent | null>(null)
  const ro = readOnly('calendario')

  const days = useMemo(() => {
    const first = new Date(month)
    first.setDate(1 - first.getDay())
    return Array.from({ length: 42 }, (_, i) => {
      const d = new Date(first)
      d.setDate(first.getDate() + i)
      return d
    })
  }, [month])

  const load = useCallback(() => {
    const from = days[0]
    const to = new Date(days[41])
    to.setHours(23, 59, 59)
    api.get<CalEvent[]>(`/calendario?de=${encodeURIComponent(from.toISOString())}&ate=${encodeURIComponent(to.toISOString())}`)
      .then(setEvents).catch((e) => setError(errMsg(e)))
  }, [days])
  useEffect(load, [load])

  const byDay = useMemo(() => {
    const m: Record<string, CalEvent[]> = {}
    for (const e of events) {
      const s = new Date(e.starts_at)
      const end = new Date(e.ends_at)
      for (const d = new Date(s.getFullYear(), s.getMonth(), s.getDate()); d <= end; d.setDate(d.getDate() + 1)) {
        ;(m[ymd(d)] ??= []).push(e)
      }
    }
    return m
  }, [events])

  const today = ymd(new Date())
  const newAt = (d: Date) => {
    if (ro) return
    const s = new Date(d)
    s.setHours(9, 0, 0, 0)
    const e = new Date(s)
    e.setHours(10)
    setEditing({ starts_at: s.toISOString(), ends_at: e.toISOString(), recurrence: 'nenhuma', participants: [] })
  }
  const upcoming = events.filter((e) => new Date(e.ends_at) >= new Date(new Date().setHours(0, 0, 0, 0)))

  return (
    <>
      <PageHeader
        title="Calendário"
        actions={!ro && <button className="btn btn-primary" onClick={() => newAt(new Date())}><Plus size={16} /> Novo evento</button>}
      />
      <Alert>{error}</Alert>
      <div className="cal-toolbar">
        <button className="icon-btn" aria-label="Mês anterior" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() - 1, 1))}><ChevronLeft size={18} /></button>
        <h2>{month.toLocaleDateString('pt-BR', { month: 'long', year: 'numeric' })}</h2>
        <button className="icon-btn" aria-label="Próximo mês" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() + 1, 1))}><ChevronRight size={18} /></button>
        <button className="btn btn-sm" onClick={() => { const d = new Date(); setMonth(new Date(d.getFullYear(), d.getMonth(), 1)) }}>Hoje</button>
      </div>
      <div className="cal-grid desktop-only">
        {WEEK.map((w) => <div key={w} className="cal-head">{w}</div>)}
        {days.map((d) => {
          const key = ymd(d)
          const list = byDay[key] ?? []
          return (
            <div key={key} className={'cal-day' + (d.getMonth() !== month.getMonth() ? ' other' : '') + (key === today ? ' today' : '')} onDoubleClick={() => newAt(d)}>
              <span className="cal-num">{d.getDate()}</span>
              {list.slice(0, 3).map((e) => (
                <button key={e.key + key} className="cal-event" onClick={() => setView(e)} title={e.title}>
                  {!e.all_day && <span className="muted">{time(e.starts_at)} </span>}{e.title}
                </button>
              ))}
              {list.length > 3 && <span className="small muted">+{list.length - 3} mais</span>}
            </div>
          )
        })}
      </div>
      <p className="muted small desktop-only">Dois cliques num dia criam um evento nele.</p>
      <div className="mobile-only-block">
        {upcoming.length === 0 ? <p className="muted">Nenhum evento neste mês daqui para frente.</p> : (
          <ul className="agenda">
            {upcoming.map((e) => (
              <li key={e.key}>
                <button onClick={() => setView(e)}>
                  <span className="agenda-date">{new Date(e.starts_at).toLocaleDateString('pt-BR', { weekday: 'short', day: '2-digit', month: '2-digit' })}</span>
                  <strong>{e.title}</strong>
                  <span className="muted small">{e.all_day ? 'Dia inteiro' : `${time(e.starts_at)}–${time(e.ends_at)}`}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>

      {view && (
        <Modal
          title={view.title}
          onClose={() => setView(null)}
          footer={
            <>
              {view.can_edit && !ro && (
                <button
                  className="btn btn-danger-ghost"
                  onClick={async () => {
                    if (!confirm(view.recurrence !== 'nenhuma' ? 'Excluir o evento e todas as repetições?' : 'Excluir este evento?')) return
                    await api.del(`/calendario/${view.id}`).catch((e) => setError(errMsg(e)))
                    setView(null)
                    load()
                  }}
                >
                  Excluir
                </button>
              )}
              <span className="spacer" />
              {view.can_edit && !ro && <button className="btn" onClick={() => { setEditing(view); setView(null) }}>Editar</button>}
              <button className="btn btn-primary" onClick={() => setView(null)}>Fechar</button>
            </>
          }
        >
          <p>
            {new Date(view.starts_at).toLocaleDateString('pt-BR', { weekday: 'long', day: '2-digit', month: 'long' })}
            {view.all_day ? ' · dia inteiro' : ` · ${time(view.starts_at)} às ${time(view.ends_at)}`}
          </p>
          {view.recurrence !== 'nenhuma' && (
            <p className="muted"><Repeat size={13} /> Repete toda {view.recurrence === 'semanal' ? 'semana' : 'mês'}{view.recurrence_until ? ` até ${view.recurrence_until.split('-').reverse().join('/')}` : ''}</p>
          )}
          {view.description && <p className="pre">{view.description}</p>}
          {view.participants.length > 0 && <p><strong>Participantes:</strong> {view.participants.map((p) => p.name).join(', ')}</p>}
          <p className="muted small">Criado por {view.created_name}</p>
        </Modal>
      )}
      {editing && <EventForm ev={editing} people={people} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); load() }} />}
    </>
  )
}

function EventForm({ ev, people, onClose, onSaved }: { ev: Partial<CalEvent>; people: Person[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({
    title: ev.title ?? '', description: ev.description ?? '', all_day: ev.all_day ?? false,
    start: isoToLocal(ev.starts_at ?? null), end: isoToLocal(ev.ends_at ?? null),
    recurrence: ev.recurrence ?? 'nenhuma', until: ev.recurrence_until ?? '', participants: (ev.participants ?? []).map((p) => p.id),
  })
  const [error, setError] = useState('')
  const save = async () => {
    let start = f.start
    let end = f.end
    if (f.all_day) {
      start = f.start.slice(0, 10) + 'T00:00'
      end = (f.end || f.start).slice(0, 10) + 'T23:59'
    }
    const body = {
      title: f.title, description: f.description, all_day: f.all_day, starts_at: localToISO(start), ends_at: localToISO(end),
      recurrence: f.recurrence, recurrence_until: f.recurrence === 'nenhuma' ? '' : f.until, participants: f.participants,
    }
    try {
      if (ev.id) await api.put(`/calendario/${ev.id}`, body)
      else await api.post('/calendario', body)
      onSaved()
    } catch (e) {
      setError(errMsg(e))
    }
  }
  return (
    <Modal wide title={ev.id ? 'Editar evento' : 'Novo evento'} onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={save}>Salvar</button></>}>
      <Alert>{error}</Alert>
      {ev.id && ev.recurrence !== 'nenhuma' && <Alert kind="info">A alteração vale para todas as repetições.</Alert>}
      <Field label="Título"><input value={f.title} autoFocus onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
      <Toggle checked={f.all_day} onChange={(v) => setF({ ...f, all_day: v })} label="Dia inteiro" />
      <div className="form-grid">
        <Field label="Início">
          <input type={f.all_day ? 'date' : 'datetime-local'} value={f.all_day ? f.start.slice(0, 10) : f.start}
            onChange={(e) => setF({ ...f, start: f.all_day ? e.target.value + 'T00:00' : e.target.value })} />
        </Field>
        <Field label="Fim">
          <input type={f.all_day ? 'date' : 'datetime-local'} value={f.all_day ? f.end.slice(0, 10) : f.end}
            onChange={(e) => setF({ ...f, end: f.all_day ? e.target.value + 'T23:59' : e.target.value })} />
        </Field>
        <Field label="Repetição">
          <select value={f.recurrence} onChange={(e) => setF({ ...f, recurrence: e.target.value as CalEvent['recurrence'] })}>
            <option value="nenhuma">Não repete</option>
            <option value="semanal">Toda semana</option>
            <option value="mensal">Todo mês</option>
          </select>
        </Field>
        {f.recurrence !== 'nenhuma' && (
          <Field label="Repetir até (opcional)"><input type="date" value={f.until} onChange={(e) => setF({ ...f, until: e.target.value })} /></Field>
        )}
      </div>
      <Field label="Descrição"><textarea rows={3} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
      <span className="field-label">Participantes</span>
      <div className="check-grid">
        {people.map((p) => (
          <label key={p.id} className="check">
            <input type="checkbox" checked={f.participants.includes(p.id)}
              onChange={(e) => setF({ ...f, participants: e.target.checked ? [...f.participants, p.id] : f.participants.filter((x) => x !== p.id) })} />
            {p.name}
          </label>
        ))}
      </div>
    </Modal>
  )
}
