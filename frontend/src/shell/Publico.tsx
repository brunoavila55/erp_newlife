import { useEffect, useState } from 'react'
import { api, errMsg } from '../api'
import { Alert, Badge, Field, Modal } from '../components/ui'
import { parseMoney } from '../format'
import { dateTime } from '../util'
import { PublicHelp } from '../modules/wiki/TiraDuvidas'

interface PublicInfo {
  tickets: { id: number; name: string }[]
  plans: boolean
  plan_cities: { id: number; name: string }[]
}

/** Ferramentas da tela de acesso que não pedem login. */
export function PublicTools() {
  const [info, setInfo] = useState<PublicInfo | null>(null)
  const [open, setOpen] = useState<'ticket' | 'plano' | 'historico' | 'cto' | 'ajuda' | null>(null)
  useEffect(() => {
    api.get<PublicInfo>('/publico/setores').then(setInfo).catch(() => {})
  }, [])
  return (
    <div className="public-tools">
      <span className="muted small">Sem login:</span>
      <button className="btn btn-sm" onClick={() => setOpen('ajuda')}>Tira-dúvidas</button>
      <button className="btn btn-sm" onClick={() => setOpen('cto')}>Consultar CTO</button>
      {open === 'ajuda' && <PublicHelp onClose={() => setOpen(null)} />}
      {open === 'cto' && <CtoLookup onClose={() => setOpen(null)} />}
      {info && info.tickets.length > 0 && <button className="btn btn-sm" onClick={() => setOpen('ticket')}>Abrir ticket</button>}
      {info?.plans && <button className="btn btn-sm" onClick={() => setOpen('plano')}>Pedir criação de plano</button>}
      {info?.plans && <button className="btn btn-sm" onClick={() => setOpen('historico')}>Planos pedidos</button>}
      {open === 'ticket' && info && <TicketForm sectors={info.tickets} onClose={() => setOpen(null)} />}
      {open === 'plano' && info && <PlanForm cities={info.plan_cities} onClose={() => setOpen(null)} />}
      {open === 'historico' && <PlanHistory onClose={() => setOpen(null)} />}
    </div>
  )
}

function TicketForm({ sectors, onClose }: { sectors: { id: number; name: string }[]; onClose: () => void }) {
  const [f, setF] = useState({ sector_id: sectors.length === 1 ? sectors[0].id : 0, requester_name: '', title: '', description: '', priority: 'media' })
  const [error, setError] = useState('')
  const [done, setDone] = useState<number | null>(null)
  return (
    <Modal wide title="Abrir ticket" onClose={onClose}
      footer={done ? <button className="btn btn-primary" onClick={onClose}>Fechar</button> : (
        <><button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => api.post<{ number: number }>('/publico/tickets', f).then((r) => setDone(r.number)).catch((e) => setError(errMsg(e)))}>Enviar</button></>
      )}>
      {done ? (
        <><div className="big-number">#{done}</div><p className="center">Ticket aberto. Guarde o número para acompanhar com a equipe.</p></>
      ) : (
        <>
          <Alert>{error}</Alert>
          {sectors.length > 1 && (
            <Field label="Para qual setor">
              <select value={f.sector_id} onChange={(e) => setF({ ...f, sector_id: Number(e.target.value) })}>
                <option value={0}>Escolha…</option>
                {sectors.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
              </select>
            </Field>
          )}
          <div className="form-grid">
            <Field label="Seu nome"><input value={f.requester_name} autoFocus onChange={(e) => setF({ ...f, requester_name: e.target.value })} /></Field>
            <Field label="Urgência">
              <select value={f.priority} onChange={(e) => setF({ ...f, priority: e.target.value })}>
                <option value="baixa">Baixa</option><option value="media">Média</option><option value="alta">Alta</option>
              </select>
            </Field>
          </div>
          <Field label="Assunto"><input value={f.title} onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
          <Field label="Descreva o problema"><textarea rows={5} value={f.description} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
        </>
      )}
    </Modal>
  )
}

function PlanForm({ cities, onClose }: { cities: { id: number; name: string }[]; onClose: () => void }) {
  const [f, setF] = useState({ requester_name: '', city_id: cities[0]?.id ?? 0, speed_mb: 600, months: 12, value: '', fixed_ip: false, client_type: 'fisica', client_other: '' })
  const [error, setError] = useState('')
  const [done, setDone] = useState<{ number: number; plan: string } | null>(null)
  const send = () => {
    const cents = parseMoney(f.value)
    if (cents === null || cents <= 0) {
      setError('Informe o valor do plano.')
      return
    }
    api.post<{ number: number; plan: string }>('/publico/planos', { ...f, value_cents: cents }).then(setDone).catch((e) => setError(errMsg(e)))
  }
  return (
    <Modal wide title="Pedir criação de plano" onClose={onClose}
      footer={done ? (
        <><button className="btn" onClick={() => { setDone(null); setF({ ...f, value: '' }) }}>Pedir outro</button><button className="btn btn-primary" onClick={onClose}>Fechar</button></>
      ) : (
        <><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={send}>Pedir</button></>
      )}>
      {done ? (
        <><p className="center">Pedido #{done.number} registrado:</p><div className="big-number plan-name">{done.plan}</div></>
      ) : (
        <>
          <Alert>{error}</Alert>
          <div className="form-grid">
            <Field label="Seu nome"><input value={f.requester_name} autoFocus onChange={(e) => setF({ ...f, requester_name: e.target.value })} /></Field>
            <Field label="Cidade">
              <select value={f.city_id} onChange={(e) => setF({ ...f, city_id: Number(e.target.value) })}>{cities.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}</select>
            </Field>
            <Field label="Velocidade (MB)"><input type="number" min={1} value={f.speed_mb} onChange={(e) => setF({ ...f, speed_mb: Number(e.target.value) })} /></Field>
            <Field label="Meses de contrato"><input type="number" min={1} value={f.months} onChange={(e) => setF({ ...f, months: Number(e.target.value) })} /></Field>
            <Field label="Valor mensal (R$)"><input inputMode="decimal" placeholder="169,90" value={f.value} onChange={(e) => setF({ ...f, value: e.target.value })} /></Field>
            <Field label="Cliente">
              <select value={f.client_type} onChange={(e) => setF({ ...f, client_type: e.target.value })}>
                <option value="fisica">Pessoa física</option><option value="juridica">Pessoa jurídica</option><option value="outro">Outro</option>
              </select>
            </Field>
          </div>
          {f.client_type === 'outro' && <Field label="Tipo de cliente"><input value={f.client_other} onChange={(e) => setF({ ...f, client_other: e.target.value })} /></Field>}
          <label className="check"><input type="checkbox" checked={f.fixed_ip} onChange={(e) => setF({ ...f, fixed_ip: e.target.checked })} /> Com IP fixo</label>
        </>
      )}
    </Modal>
  )
}

const SITUATION: Record<string, ['ok' | 'warn' | 'info' | 'muted', string]> = {
  aguardando: ['warn', 'Aguardando'], andamento: ['info', 'Em andamento'], feito: ['ok', 'Feito'], descartado: ['muted', 'Descartado'],
}

function PlanHistory({ onClose }: { onClose: () => void }) {
  const [list, setList] = useState<{ number: number; plan: string; requester: string; situation: string; handled_by: string; created_at: string }[] | null>(null)
  useEffect(() => {
    api.get<typeof list>('/publico/planos').then(setList).catch(() => setList([]))
  }, [])
  return (
    <Modal wide title="Planos pedidos" onClose={onClose}>
      {!list ? <p className="muted">Carregando…</p> : list.length === 0 ? <p className="muted">Nenhum pedido ainda.</p> : (
        <table className="table">
          <thead><tr><th>#</th><th>Plano</th><th>Quem pediu</th><th>Situação</th><th>Quando</th></tr></thead>
          <tbody>
            {list.map((p) => (
              <tr key={p.number}>
                <td>{p.number}</td><td className="small">{p.plan}</td><td>{p.requester}</td>
                <td><Badge kind={SITUATION[p.situation][0]}>{SITUATION[p.situation][1]}</Badge>{p.handled_by && <div className="muted small">{p.handled_by}</div>}</td>
                <td className="small">{dateTime(p.created_at)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Modal>
  )
}

const CTO_STATUS = { livre: ['ok', 'Livre'], quase_cheia: ['warn', 'Quase cheia'], lotada: ['danger', 'Lotada'] } as const

/** Tem vaga na PON desta CTO? */
function CtoLookup({ onClose }: { onClose: () => void }) {
  const [q, setQ] = useState('')
  const [list, setList] = useState<{ cto: string; olt: string; city: string; slot: number; port: number; capacity: number; clients: number; free: number; status: keyof typeof CTO_STATUS }[] | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    if (q.trim().length < 2) {
      setList(null)
      return
    }
    const t = setTimeout(() => {
      api.get<typeof list>('/publico/cto?cto=' + encodeURIComponent(q.trim())).then((l) => { setList(l); setError('') }).catch((e) => setError(errMsg(e)))
    }, 300)
    return () => clearTimeout(t)
  }, [q])
  return (
    <Modal wide title="Consultar CTO" onClose={onClose}>
      <Field label="Nome da CTO"><input value={q} autoFocus placeholder="Ex.: VERDE-12" onChange={(e) => setQ(e.target.value)} /></Field>
      <Alert>{error}</Alert>
      {list && (list.length === 0 ? <p className="muted">Nenhuma CTO com esse nome.</p> : (
        <table className="table">
          <thead><tr><th>CTO</th><th>Placa</th><th>Ocupação</th><th>Situação</th></tr></thead>
          <tbody>
            {list.map((c, i) => (
              <tr key={i}>
                <td><strong>{c.cto}</strong><div className="muted small">{c.olt}{c.city ? ` · ${c.city}` : ''}</div></td>
                <td className="mono">slot {c.slot} · porta {c.port}</td>
                <td>{c.clients} de {c.capacity}</td>
                <td><Badge kind={CTO_STATUS[c.status][0]}>{CTO_STATUS[c.status][1]} · {c.free} vaga(s)</Badge></td>
              </tr>
            ))}
          </tbody>
        </table>
      ))}
    </Modal>
  )
}
