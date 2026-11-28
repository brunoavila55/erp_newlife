import { useCallback, useEffect, useMemo, useState } from 'react'
import { ChevronLeft, ChevronRight, Plus, Shuffle } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import { fmtDay, ymd } from './shared'

type Kind = 'interno' | 'noturno' | 'domingo'

interface Shift {
  id: number
  name: string
  kind: Kind
  city_id: number | null
  city: string
  period: 'manha' | 'tarde' | null
  start_date: string
  end_date: string
  rest_start: string | null
  rest_end: string | null
  notes: string
}

interface Holiday {
  day: string
  name: string
}

const PERIOD = { manha: 'manhã', tarde: 'tarde' }
const label = (s: Pick<Shift, 'kind' | 'city' | 'period'>) =>
  s.kind === 'interno' ? `Interno · ${PERIOD[s.period!]}` : `${s.kind === 'noturno' ? 'Noturno' : 'Domingo'} · ${s.city}`

const addDays = (s: string, n: number) => {
  const [y, m, d] = s.split('-').map(Number)
  return ymd(new Date(y, m - 1, d + n))
}
const weekday = (s: string) => {
  const [y, m, d] = s.split('-').map(Number)
  return new Date(y, m - 1, d).getDay()
}
const covers = (sh: Shift, day: string) => sh.start_date <= day && sh.end_date >= day
const resting = (sh: Shift, day: string) => !!sh.rest_start && sh.rest_start <= day && sh.rest_end! >= day

export default function Plantao() {
  const { user, ctx } = useSession()
  const admin = isAdmin(user)
  const cities = ctx?.cidades ?? []
  const [month, setMonth] = useState(() => { const d = new Date(); return new Date(d.getFullYear(), d.getMonth(), 1) })
  const [data, setData] = useState<{ shifts: Shift[]; holidays: Holiday[] } | null>(null)
  const [ahead, setAhead] = useState<{ shifts: Shift[]; holidays: Holiday[] } | null>(null)
  const [error, setError] = useState('')
  const [edit, setEdit] = useState<Partial<Shift> | null>(null)
  const [rotation, setRotation] = useState(false)
  const [filter, setFilter] = useState('')
  const today = ymd(new Date())

  const days = useMemo(() => {
    const first = new Date(month)
    first.setDate(1 - first.getDay())
    return Array.from({ length: 42 }, (_, i) => ymd(new Date(first.getFullYear(), first.getMonth(), first.getDate() + i)))
  }, [month])

  const load = useCallback(() => {
    api.get<{ shifts: Shift[]; holidays: Holiday[] }>(`/plantao?de=${days[0]}&ate=${days[41]}`).then(setData).catch((e) => setError(errMsg(e)))
    api.get<{ shifts: Shift[]; holidays: Holiday[] }>(`/plantao?de=${today}&ate=${addDays(today, 60)}`).then(setAhead).catch(() => {})
  }, [days, today])
  useEffect(load, [load])

  const holidayMap = useMemo(() => Object.fromEntries([...(data?.holidays ?? []), ...(ahead?.holidays ?? [])].map((h) => [h.day, h.name])), [data, ahead])
  const internalDay = (d: string) => weekday(d) === 0 || !!holidayMap[d]

  const summary = useMemo(() => {
    if (!ahead) return null
    const s = ahead.shifts
    const todayShifts = s.filter((x) => covers(x, today))
    const nextSunday = (() => { let d = today; while (weekday(d) !== 0) d = addDays(d, 1); return d })()
    const upcoming = s.filter((x) => x.start_date > today).slice(0, 6)
    const gaps: { esc: string; days: string[] }[] = []
    const interno = { esc: 'Interno', days: [] as string[] }
    const night: Record<number, string[]> = {}
    const sunday: Record<number, string[]> = {}
    for (let i = 0; i <= 30; i++) {
      const d = addDays(today, i)
      if (internalDay(d)) {
        for (const p of ['manha', 'tarde'] as const) {
          if (!s.some((x) => x.kind === 'interno' && x.period === p && covers(x, d))) interno.days.push(`${fmtDay(d)} (${PERIOD[p]})`)
        }
      }
      for (const c of cities) {
        if (!s.some((x) => x.kind === 'noturno' && x.city_id === c.id && covers(x, d))) (night[c.id] ??= []).push(fmtDay(d))
        if (weekday(d) === 0 && !s.some((x) => x.kind === 'domingo' && x.city_id === c.id && covers(x, d))) (sunday[c.id] ??= []).push(fmtDay(d))
      }
    }
    if (interno.days.length) gaps.push(interno)
    for (const c of cities) {
      if (night[c.id]?.length) gaps.push({ esc: `Noturno · ${c.name}`, days: night[c.id] })
      if (sunday[c.id]?.length) gaps.push({ esc: `Domingo · ${c.name}`, days: sunday[c.id] })
    }
    return { todayShifts, nextSunday, sundayShifts: s.filter((x) => x.kind === 'domingo' && covers(x, nextSunday)), upcoming, gaps }
  }, [ahead, today, cities, holidayMap])

  const perPerson = useMemo(() => {
    const m: Record<string, number> = {}
    for (const sh of data?.shifts ?? []) {
      for (let d = sh.start_date; d <= sh.end_date; d = addDays(d, 1)) {
        if (d >= days[0] && d <= days[41] && new Date(d).getMonth() >= 0) m[sh.name] = (m[sh.name] ?? 0) + 1
      }
    }
    return Object.entries(m).sort((a, b) => b[1] - a[1])
  }, [data, days])

  if (!data) return error ? <Alert>{error}</Alert> : <Loading />
  const visible = data.shifts.filter((s) => !filter || s.kind === filter)

  return (
    <>
      <PageHeader
        title="Plantão"
        subtitle="Interno (equipe do setor) aos domingos e feriados, manhã e tarde. Noturno e domingo dos técnicos externos, por cidade."
        actions={admin && (
          <>
            <button className="btn" onClick={() => setRotation(true)}><Shuffle size={16} /> Montar rodízio</button>
            <button className="btn btn-primary" onClick={() => setEdit({ kind: 'interno', period: 'manha', start_date: today })}><Plus size={16} /> Novo turno</button>
          </>
        )}
      />
      <Alert>{error}</Alert>
      {summary && (
        <div className="grid-3">
          <div className="card">
            <h2>Hoje</h2>
            {!internalDay(today) && <p className="muted small">Hoje não é domingo nem feriado: sem plantão interno.</p>}
            {summary.todayShifts.length === 0 ? <p className="muted">Ninguém escalado hoje.</p> : (
              <ul className="plain-list">{summary.todayShifts.map((s) => <li key={s.id}><strong>{s.name}</strong> <span className="muted">{label(s)}</span></li>)}</ul>
            )}
            <h3>Domingo {fmtDay(summary.nextSunday).replace(/^\w+\.?,?\s*/, '')}</h3>
            {summary.sundayShifts.length === 0 ? <p className="muted small">Ninguém escalado.</p> : (
              <ul className="plain-list">{summary.sundayShifts.map((s) => <li key={s.id}><strong>{s.name}</strong> <span className="muted">{s.city}</span></li>)}</ul>
            )}
          </div>
          <div className="card">
            <h2>Próximas trocas</h2>
            {summary.upcoming.length === 0 ? <p className="muted">Nada escalado nos próximos 60 dias.</p> : (
              <ul className="plain-list">{summary.upcoming.map((s) => <li key={s.id}><span className="muted small">{fmtDay(s.start_date)}</span> <strong>{s.name}</strong> <span className="muted small">{label(s)}</span></li>)}</ul>
            )}
          </div>
          <div className={'card' + (summary.gaps.length ? ' attention-card' : '')}>
            <h2>Sem cobertura (30 dias)</h2>
            {summary.gaps.length === 0 ? <p className="muted">Todas as escalas cobertas.</p> : (
              <ul className="plain-list gaps">
                {summary.gaps.map((g) => <li key={g.esc}><strong>{g.esc}:</strong> <span className="small">{g.days.slice(0, 6).join(', ')}{g.days.length > 6 ? ` e mais ${g.days.length - 6}` : ''}</span></li>)}
              </ul>
            )}
          </div>
        </div>
      )}

      <div className="cal-toolbar">
        <button className="icon-btn" aria-label="Mês anterior" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() - 1, 1))}><ChevronLeft size={18} /></button>
        <h2>{month.toLocaleDateString('pt-BR', { month: 'long', year: 'numeric' })}</h2>
        <button className="icon-btn" aria-label="Próximo mês" onClick={() => setMonth(new Date(month.getFullYear(), month.getMonth() + 1, 1))}><ChevronRight size={18} /></button>
        <select className="compact" value={filter} onChange={(e) => setFilter(e.target.value)}>
          <option value="">Todas as escalas</option>
          <option value="interno">Interno</option>
          <option value="noturno">Noturno</option>
          <option value="domingo">Domingo</option>
        </select>
      </div>
      <div className="cal-grid">
        {['dom', 'seg', 'ter', 'qua', 'qui', 'sex', 'sáb'].map((w) => <div key={w} className="cal-head">{w}</div>)}
        {days.map((d) => {
          const [, m] = d.split('-').map(Number)
          const list = visible.filter((s) => covers(s, d))
          const rest = visible.filter((s) => resting(s, d))
          return (
            <div key={d} className={'cal-day' + (m - 1 !== month.getMonth() ? ' other' : '') + (d === today ? ' today' : '') + (internalDay(d) ? ' sunday' : '')}>
              <span className="cal-num">{Number(d.slice(8))}{holidayMap[d] && <span className="holiday" title={holidayMap[d]}> · {holidayMap[d]}</span>}</span>
              {list.map((s) => (
                <button key={s.id} className={'cal-event shift-' + s.kind} onClick={() => admin && setEdit(s)} title={`${s.name} — ${label(s)}${s.notes ? '\n' + s.notes : ''}`}>
                  {s.name} <span className="muted">{s.kind === 'interno' ? PERIOD[s.period!] : s.city}</span>
                </button>
              ))}
              {rest.map((s) => <span key={'r' + s.id} className="cal-rest">folga: {s.name}</span>)}
            </div>
          )
        })}
      </div>
      <div className="legend">
        <span><i className="shift-interno" /> Interno</span>
        <span><i className="shift-noturno" /> Noturno</span>
        <span><i className="shift-domingo" /> Domingo</span>
      </div>
      {perPerson.length > 0 && (
        <div className="card">
          <h2>Dias por pessoa (no período mostrado)</h2>
          <div className="chips">{perPerson.map(([n, c]) => <Badge key={n} kind="info">{n}: {c}</Badge>)}</div>
        </div>
      )}
      {edit && <ShiftForm shift={edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load() }} />}
      {rotation && <RotationForm onClose={() => setRotation(false)} onSaved={() => { setRotation(false); load() }} />}
    </>
  )
}

function usePeopleNames() {
  const [names, setNames] = useState<string[]>([])
  useEffect(() => {
    api.get<string[]>('/plantao/pessoas').then(setNames).catch(() => {})
  }, [])
  return names
}

function EscalaFields({ kind, period, cityId, set }: { kind: Kind; period: string; cityId: number | null; set: (p: { kind?: Kind; period?: string; city_id?: number | null }) => void }) {
  const { ctx } = useSession()
  return (
    <div className="form-grid">
      <Field label="Escala">
        <select value={kind} onChange={(e) => set({ kind: e.target.value as Kind, period: e.target.value === 'interno' ? 'manha' : '', city_id: e.target.value === 'interno' ? null : ctx?.cidades[0]?.id ?? null })}>
          <option value="interno">Plantão interno</option>
          <option value="noturno">Plantão noturno</option>
          <option value="domingo">Plantão de domingo</option>
        </select>
      </Field>
      {kind === 'interno' ? (
        <Field label="Período">
          <div className="segmented full">
            <button type="button" className={period === 'manha' ? 'on' : ''} onClick={() => set({ period: 'manha' })}>Manhã</button>
            <button type="button" className={period === 'tarde' ? 'on' : ''} onClick={() => set({ period: 'tarde' })}>Tarde</button>
          </div>
        </Field>
      ) : (
        <Field label="Cidade">
          <select value={cityId ?? ''} onChange={(e) => set({ city_id: Number(e.target.value) })}>
            {ctx?.cidades.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </Field>
      )}
    </div>
  )
}

function ShiftForm({ shift, onClose, onSaved }: { shift: Partial<Shift>; onClose: () => void; onSaved: () => void }) {
  const names = usePeopleNames()
  const [f, setF] = useState({
    name: shift.name ?? '', kind: shift.kind ?? 'interno' as Kind, period: shift.period ?? 'manha', city_id: shift.city_id ?? null,
    start_date: shift.start_date ?? '', end_date: shift.end_date ?? '', rest_start: shift.rest_start ?? '', rest_end: shift.rest_end ?? '', notes: shift.notes ?? '',
  })
  const [error, setError] = useState('')
  const save = async () => {
    const body = { ...f, period: f.kind === 'interno' ? f.period : '', city_id: f.kind === 'interno' ? null : f.city_id }
    try {
      if (shift.id) await api.put(`/plantao/${shift.id}`, body)
      else await api.post('/plantao', body)
      onSaved()
    } catch (e) {
      setError(errMsg(e))
    }
  }
  return (
    <Modal wide title={shift.id ? 'Editar turno' : 'Novo turno'} onClose={onClose}
      footer={
        <>
          {shift.id && <button className="btn btn-danger-ghost" onClick={async () => { if (confirm('Excluir este turno?')) { await api.del(`/plantao/${shift.id}`).catch((e) => setError(errMsg(e))); onSaved() } }}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={save}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <Field label="Quem fica de plantão" hint="Só o nome. Não precisa ter conta no sistema.">
        <input list="plantao-nomes" value={f.name} autoFocus onChange={(e) => setF({ ...f, name: e.target.value })} />
        <datalist id="plantao-nomes">{names.map((n) => <option key={n} value={n} />)}</datalist>
      </Field>
      <EscalaFields kind={f.kind} period={f.period} cityId={f.city_id} set={(p) => setF({ ...f, ...p } as typeof f)} />
      <div className="form-grid">
        <Field label="Primeiro dia"><input type="date" value={f.start_date} onChange={(e) => setF({ ...f, start_date: e.target.value, end_date: f.end_date < e.target.value ? e.target.value : f.end_date })} /></Field>
        <Field label="Último dia"><input type="date" value={f.end_date} min={f.start_date} onChange={(e) => setF({ ...f, end_date: e.target.value })} /></Field>
        <Field label="Folga: primeiro dia (opcional)" hint="Costuma ser antes do plantão. Ninguém é escalado na própria folga."><input type="date" value={f.rest_start} onChange={(e) => setF({ ...f, rest_start: e.target.value, rest_end: f.rest_end || e.target.value })} /></Field>
        <Field label="Folga: último dia"><input type="date" value={f.rest_end} min={f.rest_start} onChange={(e) => setF({ ...f, rest_end: e.target.value })} /></Field>
      </div>
      <Field label="Observação"><input value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} /></Field>
    </Modal>
  )
}

function RotationForm({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const known = usePeopleNames()
  const [f, setF] = useState({ people: '', kind: 'interno' as Kind, period: 'manha', city_id: null as number | null, start_date: ymd(new Date()), days_per_shift: 7, shifts: 8, rest_days_before: 0, notes: '' })
  const [error, setError] = useState('')
  const people = f.people.split('\n').map((s) => s.trim()).filter(Boolean)
  const save = async () => {
    try {
      await api.post('/plantao/rodizio', { ...f, people, period: f.kind === 'interno' ? f.period : '', city_id: f.kind === 'interno' ? null : f.city_id })
      onSaved()
    } catch (e) {
      setError(errMsg(e))
    }
  }
  return (
    <Modal wide title="Montar rodízio" onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" disabled={!people.length} onClick={save}>Criar {f.shifts} turno(s)</button></>}>
      <Alert>{error}</Alert>
      <p className="muted">Cada pessoa fica com um turno, na ordem da lista, e o rodízio recomeça. No interno, cada turno é um domingo ou feriado; no de domingo, um domingo; no noturno, turnos seguidos de N dias. Nada é gravado se houver conflito.</p>
      <EscalaFields kind={f.kind} period={f.period} cityId={f.city_id} set={(p) => setF({ ...f, ...p } as typeof f)} />
      <div className="form-grid">
        <Field label="Pessoas (uma por linha, na ordem)" hint={known.length ? `Já usados: ${known.slice(0, 6).join(', ')}` : undefined}>
          <textarea rows={6} value={f.people} onChange={(e) => setF({ ...f, people: e.target.value })} />
        </Field>
        <div>
          <Field label="Começa em"><input type="date" value={f.start_date} onChange={(e) => setF({ ...f, start_date: e.target.value })} /></Field>
          <Field label="Quantidade de turnos"><input type="number" min={1} max={104} value={f.shifts} onChange={(e) => setF({ ...f, shifts: Number(e.target.value) })} /></Field>
          {f.kind === 'noturno' && <Field label="Dias por turno"><input type="number" min={1} max={31} value={f.days_per_shift} onChange={(e) => setF({ ...f, days_per_shift: Number(e.target.value) })} /></Field>}
          <Field label="Folga de um dia, quantos dias antes do turno (0 = sem folga)"><input type="number" min={0} max={7} value={f.rest_days_before} onChange={(e) => setF({ ...f, rest_days_before: Number(e.target.value) })} /></Field>
        </div>
      </div>
      <Field label="Observação"><input value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} /></Field>
    </Modal>
  )
}
