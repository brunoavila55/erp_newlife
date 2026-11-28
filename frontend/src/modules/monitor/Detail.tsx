import { useCallback, useEffect, useState } from 'react'
import { Check, Copy, Download, Eye, RefreshCw, Wrench } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Field, Loading, Modal } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import { dateTime } from '../../util'
import { isoToLocal, localToISO } from '../workspace/shared'
import { STATE, since, type Equipment } from './shared'

interface DetailData {
  equipment: Equipment
  access_user: string
  has_password: boolean
  has_backup: boolean
  notes: string
  photos: { id: number; category: 'principal' | 'geral' | 'backup'; position: number; name: string }[]
  open_ticket_number: number | null
}

interface History {
  checks: { ok: boolean; latency_ms: number | null; error: string; at: string }[]
  drops: { started_at: string; ended_at: string | null; error: string; ticket_number: number | null }[]
}

function CopyButton({ value, label }: { value: string | (() => Promise<string>); label: string }) {
  const [done, setDone] = useState(false)
  return (
    <button
      className="btn btn-sm"
      onClick={async () => {
        const v = typeof value === 'string' ? value : await value()
        await navigator.clipboard.writeText(v)
        setDone(true)
        setTimeout(() => setDone(false), 1500)
      }}
    >
      {done ? <Check size={13} /> : <Copy size={13} />} {done ? 'Copiado' : label}
    </button>
  )
}

/** Latência das últimas horas (uma série, com quedas marcadas). */
function LatencyChart({ checks }: { checks: History['checks'] }) {
  if (checks.length < 2) return <p className="muted small">Ainda sem histórico suficiente.</p>
  const W = 560
  const H = 120
  const t0 = new Date(checks[0].at).getTime()
  const t1 = new Date(checks[checks.length - 1].at).getTime() || t0 + 1
  const maxL = Math.max(10, ...checks.map((c) => c.latency_ms ?? 0))
  const x = (t: string) => ((new Date(t).getTime() - t0) / (t1 - t0 || 1)) * (W - 40) + 36
  const y = (v: number) => H - 18 - (v / maxL) * (H - 30)
  let path = ''
  for (const c of checks) {
    if (c.ok && c.latency_ms != null) path += `${path && !path.endsWith('|') ? 'L' : 'M'}${x(c.at).toFixed(1)},${y(c.latency_ms).toFixed(1)}`
    else path += '|'
  }
  const d = path.split('|').filter(Boolean).map((s) => (s.startsWith('M') ? s : 'M' + s.slice(1))).join(' ')
  const fails = checks.filter((c) => !c.ok)
  return (
    <figure className="chart" aria-label={`Latência: máximo de ${maxL} ms no período`}>
      <svg viewBox={`0 0 ${W} ${H}`} role="img">
        <line x1={36} x2={W - 4} y1={H - 18} y2={H - 18} stroke="var(--grid)" />
        <line x1={36} x2={W - 4} y1={y(maxL)} y2={y(maxL)} stroke="var(--grid)" strokeDasharray="3 3" />
        <text x={30} y={y(maxL) + 4} textAnchor="end" className="chart-axis">{maxL} ms</text>
        <text x={30} y={H - 14} textAnchor="end" className="chart-axis">0</text>
        {fails.map((f, i) => <line key={i} x1={x(f.at)} x2={x(f.at)} y1={8} y2={H - 18} stroke="#d93025" strokeOpacity={0.35} strokeWidth={2} />)}
        <path d={d} fill="none" stroke="var(--series-1)" strokeWidth={2} strokeLinejoin="round" />
        <text x={36} y={H - 2} className="chart-axis">{new Date(t0).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })}</text>
        <text x={W - 4} y={H - 2} textAnchor="end" className="chart-axis">{new Date(t1).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })}</text>
      </svg>
      <figcaption className="muted small">Latência do ping. Faixas vermelhas: verificações sem resposta.</figcaption>
    </figure>
  )
}

export default function Detail({ id, onClose, onChanged, onEdit }: { id: number; onClose: () => void; onChanged?: () => void; onEdit?: (e: Equipment) => void }) {
  const { user } = useSession()
  const [d, setD] = useState<DetailData | null>(null)
  const [h, setH] = useState<History | null>(null)
  const [hours, setHours] = useState(24)
  const [error, setError] = useState('')
  const [password, setPassword] = useState<string | null>(null)
  const [maint, setMaint] = useState(false)
  const [busy, setBusy] = useState(false)
  const load = useCallback(() => {
    api.get<DetailData>(`/monitor/equipamentos/${id}`).then(setD).catch((e) => setError(errMsg(e)))
  }, [id])
  useEffect(load, [load])
  useEffect(() => {
    api.get<History>(`/monitor/equipamentos/${id}/historico?horas=${hours}`).then(setH).catch(() => {})
  }, [id, hours])

  const reveal = async () => {
    const r = await api.post<{ password: string }>(`/monitor/equipamentos/${id}/senha`)
    setPassword(r.password)
    return r.password
  }
  const e = d?.equipment
  const s = e ? STATE[e.state] : null
  const main = d?.photos.find((p) => p.category === 'principal')
  return (
    <Modal wide title={e ? e.name : 'Equipamento'} onClose={onClose}
      footer={
        <>
          {e && isAdmin(user) && onEdit && <button className="btn" onClick={() => onEdit(e)}>Editar</button>}
          {e && isAdmin(user) && <button className="btn" onClick={() => setMaint(true)}><Wrench size={14} /> Manutenção</button>}
          <span className="spacer" />
          {e && (
            <button className="btn" disabled={busy} onClick={async () => {
              setBusy(true)
              try { await api.post(`/monitor/equipamentos/${id}/verificar`); load(); onChanged?.() } catch (err) { setError(errMsg(err)) } finally { setBusy(false) }
            }}><RefreshCw size={14} /> {busy ? 'Verificando…' : 'Verificar agora'}</button>
          )}
          <button className="btn btn-primary" onClick={onClose}>Fechar</button>
        </>
      }>
      <Alert>{error}</Alert>
      {!d || !e || !s ? <Loading /> : (
        <div className="eq-detail">
          <div className="eq-head">
            <span className="state-dot big" style={{ background: s.color }} />
            <div>
              <Badge kind={s.tone}>{s.label}</Badge> <span className="muted small">desde {dateTime(e.status_since)}</span>
              <div className="small muted">
                {e.latency_ms != null && e.state !== 'offline' && <>Latência {e.latency_ms} ms · </>}
                Última verificação {since(e.checked_at)}
                {e.last_error && e.state === 'offline' && <> · {e.last_error}</>}
              </div>
              {e.maintenance_until && new Date(e.maintenance_until) > new Date() && <div className="small warn-text">Em manutenção até {dateTime(e.maintenance_until)}</div>}
              {d.open_ticket_number && <div className="small">Atendimento aberto: ticket #{d.open_ticket_number}</div>}
            </div>
          </div>
          <div className="grid-2">
            <div>
              <dl className="kv">
                <dt>IP / host</dt><dd className="mono">{e.target} <CopyButton value={e.target} label="Copiar" /></dd>
                <dt>Login</dt><dd>{d.access_user ? <><span className="mono">{d.access_user}</span> <CopyButton value={d.access_user} label="Copiar" /></> : <span className="muted">não cadastrado</span>}</dd>
                <dt>Senha</dt>
                <dd>
                  {d.has_password ? (
                    <>
                      <span className="mono">{password ?? '••••••••'}</span>{' '}
                      {password === null && <button className="btn btn-sm" onClick={() => reveal().catch((err) => setError(errMsg(err)))}><Eye size={13} /> Mostrar</button>}{' '}
                      <CopyButton value={() => (password !== null ? Promise.resolve(password) : reveal())} label="Copiar" />
                    </>
                  ) : <span className="muted">não cadastrada</span>}
                </dd>
                <dt>Fabricante / modelo</dt><dd>{[e.manufacturer, e.model].filter(Boolean).join(' · ') || '—'}</dd>
                <dt>Verificação</dt><dd className="small">a cada {e.interval_s} s · tempo limite {e.timeout_s} s · latência alta acima de {e.latency_limit_ms} ms</dd>
                <dt>Tickets de queda</dt><dd>{e.open_ticket ? 'Sim' : 'Não'}</dd>
              </dl>
              {d.has_backup && <a className="btn btn-sm" href={`/api/monitor/equipamentos/${id}/backup.txt`}><Download size={13} /> Baixar backup (.txt)</a>}
              {d.notes && <p className="pre task-desc">{d.notes}</p>}
            </div>
            <div>
              {main && <img className="eq-photo" src={`/api/monitor/fotos/${main.id}`} alt={`Foto de ${e.name}`} />}
              <div className="photo-strip">
                {d.photos.filter((p) => p.category !== 'principal').map((p) => (
                  <a key={p.id} href={`/api/monitor/fotos/${p.id}`} target="_blank" rel="noreferrer" title={p.name}>
                    <img className="thumb-lg" src={`/api/monitor/fotos/${p.id}`} alt={p.category === 'backup' ? 'Print de backup' : 'Foto do local'} />
                    <span className="small muted">{p.category === 'backup' ? 'Print de backup' : 'Foto'}</span>
                  </a>
                ))}
              </div>
            </div>
          </div>
          <div className="row-between">
            <h3>Histórico</h3>
            <select className="compact" value={hours} onChange={(ev) => setHours(Number(ev.target.value))}>
              <option value={6}>6 horas</option><option value={24}>24 horas</option><option value={168}>7 dias</option><option value={720}>30 dias</option>
            </select>
          </div>
          {h && <LatencyChart checks={h.checks} />}
          {h && h.drops.length > 0 && (
            <table className="table">
              <thead><tr><th>Caiu</th><th>Voltou</th><th>Motivo</th><th>Ticket</th></tr></thead>
              <tbody>
                {h.drops.slice(0, 10).map((x, i) => (
                  <tr key={i}><td>{dateTime(x.started_at)}</td><td>{x.ended_at ? dateTime(x.ended_at) : <Badge kind="danger">fora do ar</Badge>}</td><td className="small">{x.error}</td><td>{x.ticket_number ? `#${x.ticket_number}` : '—'}</td></tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
      {maint && e && (
        <MaintenanceModal e={e} onClose={() => setMaint(false)} onDone={() => { setMaint(false); load(); onChanged?.() }} />
      )}
    </Modal>
  )
}

function MaintenanceModal({ e, onClose, onDone }: { e: Equipment; onClose: () => void; onDone: () => void }) {
  const [until, setUntil] = useState(isoToLocal(e.maintenance_until ?? new Date(Date.now() + 2 * 3600 * 1000).toISOString()))
  const [error, setError] = useState('')
  const active = e.maintenance_until && new Date(e.maintenance_until) > new Date()
  return (
    <Modal title={`Manutenção: ${e.name}`} onClose={onClose}
      footer={
        <>
          {active && <button className="btn btn-danger-ghost" onClick={() => api.post(`/monitor/equipamentos/${e.id}/manutencao`, { until: '' }).then(onDone).catch((x) => setError(errMsg(x)))}>Encerrar agora</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => api.post(`/monitor/equipamentos/${e.id}/manutencao`, { until: localToISO(until) }).then(onDone).catch((x) => setError(errMsg(x)))}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <p className="muted">Durante a manutenção a coleta continua, mas quedas não abrem tickets nem somam no contador. Ao terminar, o equipamento é confirmado de novo.</p>
      <Field label="Até"><input type="datetime-local" value={until} onChange={(ev) => setUntil(ev.target.value)} /></Field>
    </Modal>
  )
}
