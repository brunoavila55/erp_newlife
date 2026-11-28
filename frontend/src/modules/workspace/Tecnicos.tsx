import { useCallback, useEffect, useState } from 'react'
import { Download, LogIn, LogOut, Plus } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader, Toggle } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import { dateTime } from '../../util'
import { downloadCSV, isoToLocal, localToISO, ymd } from './shared'

interface Tech {
  id: number
  name: string
  company: string
  active: boolean
  open_visit: number | null
  in_since: string | null
}

interface Visit {
  id: number
  technician_id: number
  technician: string
  company: string
  check_in: string
  check_out: string | null
  notes: string
  activities: string
  in_by: string
  out_by: string
  minutes: number | null
}

interface ReportRow {
  technician_id: number
  technician: string
  company: string
  visits: number
  minutes: number
  open: number
}

const hours = (m: number) => `${Math.floor(m / 60)}h${String(m % 60).padStart(2, '0')}`

/** Técnicos externos: quem está aqui agora, entrada/saída e horas no período. */
export default function Tecnicos() {
  const { readOnly } = useSession()
  const ro = readOnly('tecnicos')
  const [tab, setTab] = useState<'agora' | 'registros'>('agora')
  const [list, setList] = useState<Tech[] | null>(null)
  const [error, setError] = useState('')
  const [edit, setEdit] = useState<Partial<Tech> | null>(null)
  const [out, setOut] = useState<Tech | null>(null)
  const [showInactive, setShowInactive] = useState(false)
  const load = useCallback(() => api.get<Tech[]>('/tecnicos').then(setList).catch((e) => setError(errMsg(e))), [])
  useEffect(() => {
    load()
  }, [load])

  const checkIn = async (t: Tech) => {
    try {
      await api.post(`/tecnicos/${t.id}/entrada`, {})
      load()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  const inside = (list ?? []).filter((t) => t.open_visit)
  const others = (list ?? []).filter((t) => !t.open_visit && (showInactive || t.active))
  return (
    <>
      <PageHeader
        title="Técnicos"
        subtitle="Prestadores que vêm ao setor. Marque a entrada e a saída e anote o que foi feito."
        actions={!ro && <button className="btn btn-primary" onClick={() => setEdit({ name: '', company: '', active: true })}><Plus size={16} /> Novo técnico</button>}
      />
      <div className="segmented tabs">
        <button className={tab === 'agora' ? 'on' : ''} onClick={() => setTab('agora')}>Entrada e saída</button>
        <button className={tab === 'registros' ? 'on' : ''} onClick={() => setTab('registros')}>Registros e horas</button>
      </div>
      <Alert>{error}</Alert>
      {tab === 'agora' && (!list ? <Loading /> : (
        <>
          <div className="card flush">
            <h2 className="pad-h">Aqui agora ({inside.length})</h2>
            {inside.length === 0 ? <div className="empty">Nenhum técnico com entrada aberta.</div> : (
              <ul className="desk-list">
                {inside.map((t) => (
                  <li key={t.id}>
                    <span><strong>{t.name}</strong> <span className="muted small">{t.company}</span><div className="muted small">desde {dateTime(t.in_since!)}</div></span>
                    {!ro && <button className="btn btn-sm btn-primary" onClick={() => setOut(t)}><LogOut size={14} /> Marcar saída</button>}
                  </li>
                ))}
              </ul>
            )}
          </div>
          <div className="card flush">
            <div className="card-head pad-h"><h2>Cadastro</h2><Toggle checked={showInactive} onChange={setShowInactive} label="Mostrar desativados" /></div>
            {others.length === 0 ? <div className="empty">Cadastre os técnicos que costumam vir ao setor.</div> : (
              <ul className="desk-list">
                {others.map((t) => (
                  <li key={t.id} className={t.active ? '' : 'muted'}>
                    <span><button className="link strong" onClick={() => setEdit(t)}>{t.name}</button> <span className="muted small">{t.company}</span> {!t.active && <Badge kind="muted">Desativado</Badge>}</span>
                    {!ro && t.active && <button className="btn btn-sm" onClick={() => checkIn(t)}><LogIn size={14} /> Marcar entrada</button>}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      ))}
      {tab === 'registros' && <Visits techs={list ?? []} />}
      {edit && <TechForm t={edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load() }} />}
      {out && <CheckOut t={out} onClose={() => setOut(null)} onDone={() => { setOut(null); load() }} />}
    </>
  )
}

function TechForm({ t, onClose, onSaved }: { t: Partial<Tech>; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState(t)
  const [error, setError] = useState('')
  return (
    <Modal title={t.id ? 'Editar técnico' : 'Novo técnico'} onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={() => (f.id ? api.put(`/tecnicos/${f.id}`, f) : api.post('/tecnicos', f)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button></>}>
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.name ?? ''} autoFocus onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <Field label="Empresa"><input value={f.company ?? ''} onChange={(e) => setF({ ...f, company: e.target.value })} /></Field>
      {t.id && <Toggle checked={!!f.active} onChange={(v) => setF({ ...f, active: v })} label={f.active ? 'Ativo' : 'Desativado'} />}
    </Modal>
  )
}

function CheckOut({ t, onClose, onDone }: { t: Tech; onClose: () => void; onDone: () => void }) {
  const [activities, setActivities] = useState('')
  const [error, setError] = useState('')
  return (
    <Modal title={`Saída de ${t.name}`} onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={() => api.post(`/tecnicos/visitas/${t.open_visit}/saida`, { activities }).then(onDone).catch((e) => setError(errMsg(e)))}>Marcar saída agora</button></>}>
      <Alert>{error}</Alert>
      <p className="muted">Entrada às {dateTime(t.in_since!)}.</p>
      <Field label="O que foi feito"><textarea rows={4} value={activities} autoFocus onChange={(e) => setActivities(e.target.value)} /></Field>
    </Modal>
  )
}

function Visits({ techs }: { techs: Tech[] }) {
  const { user } = useSession()
  const now = new Date()
  const [from, setFrom] = useState(ymd(new Date(now.getFullYear(), now.getMonth(), 1)))
  const [to, setTo] = useState(ymd(now))
  const [tech, setTech] = useState(0)
  const [data, setData] = useState<{ visits: Visit[]; report: ReportRow[] } | null>(null)
  const [error, setError] = useState('')
  const [edit, setEdit] = useState<Visit | null>(null)
  const load = useCallback(() => {
    api.get<{ visits: Visit[]; report: ReportRow[] }>(`/tecnicos/visitas?de=${from}&ate=${to}&tecnico=${tech}`).then(setData).catch((e) => setError(errMsg(e)))
  }, [from, to, tech])
  useEffect(load, [load])
  return (
    <>
      <div className="filters">
        <label className="inline">De <input type="date" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
        <label className="inline">até <input type="date" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        <select value={tech} onChange={(e) => setTech(Number(e.target.value))}>
          <option value={0}>Todos os técnicos</option>
          {techs.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
        </select>
        {data && data.visits.length > 0 && (
          <button className="btn btn-sm" onClick={() => downloadCSV(`tecnicos_${from}_${to}.csv`, [
            ['Técnico', 'Empresa', 'Entrada', 'Saída', 'Horas', 'Atividades', 'Observação', 'Entrada por', 'Saída por'],
            ...data.visits.map((v) => [v.technician, v.company, dateTime(v.check_in), v.check_out ? dateTime(v.check_out) : '', v.minutes != null ? hours(v.minutes) : '', v.activities, v.notes, v.in_by, v.out_by]),
          ])}><Download size={14} /> Exportar CSV</button>
        )}
      </div>
      <Alert>{error}</Alert>
      {!data ? <Loading /> : data.visits.length === 0 ? <Empty>Nenhum registro no período.</Empty> : (
        <>
          <div className="card flush">
            <h2 className="pad-h">Horas no período</h2>
            <table className="table">
              <thead><tr><th>Técnico</th><th>Empresa</th><th className="num">Visitas</th><th className="num">Horas</th></tr></thead>
              <tbody>
                {data.report.map((r) => (
                  <tr key={r.technician_id}><td>{r.technician}</td><td>{r.company}</td><td className="num">{r.visits}</td><td className="num">{hours(r.minutes)}{r.open > 0 && <span className="muted small"> + {r.open} em aberto</span>}</td></tr>
                ))}
              </tbody>
            </table>
          </div>
          <div className="card flush">
            <table className="table clickable">
              <thead><tr><th>Técnico</th><th>Entrada</th><th>Saída</th><th className="num">Tempo</th><th>Atividades</th></tr></thead>
              <tbody>
                {data.visits.map((v) => (
                  <tr key={v.id} onClick={() => setEdit(v)}>
                    <td>{v.technician}</td>
                    <td>{dateTime(v.check_in)}<div className="muted small">{v.in_by}</div></td>
                    <td>{v.check_out ? dateTime(v.check_out) : <Badge kind="info">aqui agora</Badge>}</td>
                    <td className="num">{v.minutes != null ? hours(v.minutes) : '—'}</td>
                    <td className="small">{v.activities || <span className="muted">—</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {edit && <VisitForm v={edit} admin={isAdmin(user)} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load() }} />}
    </>
  )
}

function VisitForm({ v, admin, onClose, onSaved }: { v: Visit; admin: boolean; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ check_in: isoToLocal(v.check_in), check_out: isoToLocal(v.check_out), notes: v.notes, activities: v.activities })
  const [error, setError] = useState('')
  return (
    <Modal title={`Visita de ${v.technician}`} onClose={onClose}
      footer={
        <>
          {admin && <button className="btn btn-danger-ghost" onClick={() => confirm('Excluir este registro?') && api.del(`/tecnicos/visitas/${v.id}`).then(onSaved).catch((e) => setError(errMsg(e)))}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => api.put(`/tecnicos/visitas/${v.id}`, { ...f, check_in: localToISO(f.check_in), check_out: localToISO(f.check_out) }).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <div className="form-grid">
        <Field label="Entrada" hint={admin ? undefined : 'Só o admin corrige horários.'}><input type="datetime-local" disabled={!admin} value={f.check_in} onChange={(e) => setF({ ...f, check_in: e.target.value })} /></Field>
        <Field label="Saída"><input type="datetime-local" disabled={!admin} value={f.check_out} onChange={(e) => setF({ ...f, check_out: e.target.value })} /></Field>
      </div>
      <Field label="Atividades"><textarea rows={3} value={f.activities} onChange={(e) => setF({ ...f, activities: e.target.value })} /></Field>
      <Field label="Observação"><input value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} /></Field>
    </Modal>
  )
}
