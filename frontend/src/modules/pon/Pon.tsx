import { useCallback, useEffect, useMemo, useState } from 'react'
import { Download, Plus, Search, Upload } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import { downloadCSV } from '../workspace/shared'

interface Port {
  id: number
  port: number
  board: string
  capacity: number
  clients: number
  free: number
  usage: number
  status: 'livre' | 'quase_cheia' | 'lotada'
  ctos: string[]
  notes: string
}
interface Slot { id: number; number: number; name: string; ports: Port[] }
interface OLT { id: number; name: string; city_id: number | null; city: string; slots: Slot[] }

const STATUS = { livre: ['Livre', 'ok'], quase_cheia: ['Quase cheia', 'warn'], lotada: ['Lotada', 'danger'] } as const

/** Ocupação das portas PON e viabilidade por CTO. */
export default function Pon() {
  const { user, ctx } = useSession()
  const admin = isAdmin(user)
  const [olts, setOlts] = useState<OLT[] | null>(null)
  const [oltId, setOltId] = useState(0)
  const [q, setQ] = useState('')
  const [filter, setFilter] = useState('')
  const [error, setError] = useState('')
  const [editPort, setEditPort] = useState<(Partial<Port> & { slot_id?: number }) | null>(null)
  const [newOlt, setNewOlt] = useState(false)
  const [importing, setImporting] = useState(false)
  const load = useCallback(() => api.get<OLT[]>('/pon').then(setOlts).catch((e) => setError(errMsg(e))), [])
  useEffect(() => {
    load()
  }, [load])
  const olt = olts?.find((o) => o.id === oltId) ?? olts?.[0]
  const term = q.trim().toUpperCase()
  const slots = useMemo(() => (olt?.slots ?? []).map((s) => ({
    ...s,
    ports: s.ports.filter((p) => (!filter || p.status === filter) && (!term || p.board === term || p.ctos.some((c) => c.includes(term)))),
  })).filter((s) => s.ports.length || (!term && !filter)), [olt, term, filter])
  const totals = useMemo(() => {
    const ports = (olt?.slots ?? []).flatMap((s) => s.ports)
    return { ports: ports.length, clients: ports.reduce((a, p) => a + p.clients, 0), capacity: ports.reduce((a, p) => a + p.capacity, 0), full: ports.filter((p) => p.status === 'lotada').length, almost: ports.filter((p) => p.status === 'quase_cheia').length }
  }, [olt])

  if (!olts) return error ? <Alert>{error}</Alert> : <Loading />
  return (
    <>
      <PageHeader title="Portas PON / CTOs" subtitle="Quantas vagas cada porta da OLT ainda tem e quais CTOs estão nela."
        actions={
          <>
            {olt && <button className="btn" onClick={() => downloadCSV(`pon_${olt.name}.csv`, [['placa_pon', 'clientes_atuais', 'capacidade_total', 'vagas', 'situacao', 'ctos', 'observacoes'],
              ...olt.slots.flatMap((s) => s.ports.map((p) => [p.board, p.clients, p.capacity, p.free, STATUS[p.status][0], p.ctos.join(', '), p.notes]))])}><Download size={15} /> CSV</button>}
            {admin && olt && <button className="btn" onClick={() => setImporting(true)}><Upload size={15} /> Importar planilha</button>}
            {admin && <button className="btn btn-primary" onClick={() => setNewOlt(true)}><Plus size={15} /> Nova OLT</button>}
          </>
        } />
      <Alert>{error}</Alert>
      {olts.length === 0 ? <Empty>Nenhuma OLT cadastrada. {admin ? 'Cadastre uma OLT e importe a planilha de ocupação.' : ''}</Empty> : (
        <>
          {olts.length > 1 && (
            <div className="map-tabs">
              {olts.map((o) => <button key={o.id} className={o.id === olt?.id ? 'on' : ''} onClick={() => setOltId(o.id)}>{o.name}{o.city && <span className="muted small"> · {o.city}</span>}</button>)}
            </div>
          )}
          {olt && (
            <>
              <div className="action-row">
                <div className="action-card"><strong>{totals.ports}</strong><span>portas</span></div>
                <div className="action-card"><strong>{totals.capacity ? Math.round((totals.clients / totals.capacity) * 100) : 0}%</strong><span>ocupação ({totals.clients} de {totals.capacity})</span></div>
                <div className={'action-card' + (totals.full ? ' alarm' : '')}><strong>{totals.full}</strong><span>lotadas</span></div>
                <div className={'action-card' + (totals.almost ? ' attention' : '')}><strong>{totals.almost}</strong><span>quase cheias (até 5 vagas)</span></div>
              </div>
              <div className="filters">
                <div className="search-input"><Search size={15} /><input placeholder="Nome da CTO ou placa (ex.: 3-4)" value={q} onChange={(e) => setQ(e.target.value)} autoFocus /></div>
                <select value={filter} onChange={(e) => setFilter(e.target.value)}>
                  <option value="">Todas</option><option value="livre">Livres</option><option value="quase_cheia">Quase cheias</option><option value="lotada">Lotadas</option>
                </select>
              </div>
              {slots.length === 0 ? <Empty>Nada encontrado.</Empty> : slots.map((s) => (
                <section key={s.id} className="card">
                  <div className="card-head">
                    <h2>{s.name || `Slot ${s.number}`}</h2>
                    {admin && <SlotActions slot={s} onChanged={load} onAddPort={() => setEditPort({ slot_id: s.id, capacity: 128, clients: 0, ctos: [] })} />}
                  </div>
                  <div className="pon-grid">
                    {s.ports.map((p) => (
                      <button key={p.id} className={'pon-port st-' + p.status} onClick={() => admin && setEditPort(p)} title={p.notes || undefined}>
                        <span className="row-between"><strong>{p.board}</strong><Badge kind={STATUS[p.status][1]}>{p.free} vaga(s)</Badge></span>
                        <span className="meter" aria-label={`${Math.round(p.usage * 100)}% ocupada`}><span style={{ width: `${Math.min(100, p.usage * 100)}%` }} /></span>
                        <span className="small muted">{p.clients} de {p.capacity}</span>
                        <span className="pon-ctos small">{p.ctos.map((c) => <span key={c} className={term && c.includes(term) ? 'hit' : ''}>{c}</span>)}</span>
                      </button>
                    ))}
                  </div>
                </section>
              ))}
              {admin && <AddSlot olt={olt} onDone={load} />}
            </>
          )}
        </>
      )}
      {editPort && <PortForm port={editPort} onClose={() => setEditPort(null)} onSaved={() => { setEditPort(null); load() }} />}
      {newOlt && <OltForm cities={ctx?.cidades ?? []} onClose={() => setNewOlt(false)} onSaved={() => { setNewOlt(false); load() }} />}
      {importing && olt && <ImportCSV olt={olt} onClose={() => setImporting(false)} onDone={() => { setImporting(false); load() }} />}
    </>
  )
}

function SlotActions({ slot, onChanged, onAddPort }: { slot: Slot; onChanged: () => void; onAddPort: () => void }) {
  return (
    <span className="actions">
      <button className="btn btn-sm" onClick={onAddPort}>+ Porta</button>
      {slot.ports.length === 0 && (
        <button className="btn btn-sm" onClick={() => api.post(`/pon/slots/${slot.id}/gerar`, { from: 1, to: 16, capacity: 128 }).then(onChanged)}>Gerar portas 1–16</button>
      )}
      <button className="btn btn-sm btn-danger-ghost" onClick={() => confirm(`Excluir o ${slot.name} e as portas dele?`) && api.del(`/pon/slots/${slot.id}`).then(onChanged)}>Excluir slot</button>
    </span>
  )
}

function AddSlot({ olt, onDone }: { olt: OLT; onDone: () => void }) {
  const [n, setN] = useState('')
  const [error, setError] = useState('')
  return (
    <form className="card inline-form" onSubmit={(e) => { e.preventDefault(); api.post(`/pon/olts/${olt.id}/slots`, { number: Number(n) }).then(() => { setN(''); setError(''); onDone() }).catch((x) => setError(errMsg(x))) }}>
      <input type="number" min={1} max={64} placeholder="Número do novo slot" value={n} onChange={(e) => setN(e.target.value)} required />
      <button className="btn">Adicionar slot</button>
      {error && <span className="danger-text small">{error}</span>}
    </form>
  )
}

function PortForm({ port, onClose, onSaved }: { port: Partial<Port> & { slot_id?: number }; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ port: port.port ?? 1, capacity: port.capacity ?? 128, clients: port.clients ?? 0, ctos: (port.ctos ?? []).join('\n'), notes: port.notes ?? '' })
  const [error, setError] = useState('')
  const body = { ...f, ctos: f.ctos.split(/[\n,]/) }
  return (
    <Modal title={port.id ? `Porta ${port.board}` : 'Nova porta'} onClose={onClose}
      footer={
        <>
          {port.id && <button className="btn btn-danger-ghost" onClick={() => confirm('Excluir esta porta?') && api.del(`/pon/portas/${port.id}`).then(onSaved)}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => (port.id ? api.put(`/pon/portas/${port.id}`, body) : api.post(`/pon/slots/${port.slot_id}/portas`, body)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <div className="form-grid three">
        {!port.id && <Field label="Porta"><input type="number" min={1} max={64} value={f.port} onChange={(e) => setF({ ...f, port: Number(e.target.value) })} /></Field>}
        <Field label="Clientes"><input type="number" min={0} value={f.clients} onChange={(e) => setF({ ...f, clients: Number(e.target.value) })} /></Field>
        <Field label="Capacidade"><input type="number" min={1} value={f.capacity} onChange={(e) => setF({ ...f, capacity: Number(e.target.value) })} /></Field>
      </div>
      <Field label="CTOs (uma por linha)"><textarea rows={6} className="mono" value={f.ctos} onChange={(e) => setF({ ...f, ctos: e.target.value })} /></Field>
      <Field label="Observações"><input value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} /></Field>
    </Modal>
  )
}

function OltForm({ cities, onClose, onSaved }: { cities: { id: number; name: string }[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState<{ name: string; city_id: number | null }>({ name: '', city_id: cities[0]?.id ?? null })
  const [error, setError] = useState('')
  return (
    <Modal title="Nova OLT" onClose={onClose} footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={() => api.post('/pon/olts', f).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button></>}>
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.name} autoFocus placeholder="OLT São Gabriel" onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <Field label="Cidade">
        <select value={f.city_id ?? ''} onChange={(e) => setF({ ...f, city_id: e.target.value ? Number(e.target.value) : null })}>
          <option value="">—</option>{cities.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
        </select>
      </Field>
    </Modal>
  )
}

function ImportCSV({ olt, onClose, onDone }: { olt: OLT; onClose: () => void; onDone: () => void }) {
  const [text, setText] = useState('')
  const [preview, setPreview] = useState<{ rows: number; rejected: { line: number; board: string; reason: string }[] } | null>(null)
  const [error, setError] = useState('')
  const send = async (dry: boolean) => {
    setError('')
    try {
      const r = await (await api.raw(`/pon/olts/${olt.id}/importar${dry ? '?previa=1' : ''}`, 'POST', new Blob([text], { type: 'text/csv' }))).json()
      if (dry) setPreview(r)
      else onDone()
    } catch (e) {
      setError(errMsg(e))
    }
  }
  return (
    <Modal wide title={`Importar planilha · ${olt.name}`} onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button>{preview && preview.rows > 0 && <button className="btn btn-primary" onClick={() => send(false)}>Atualizar {preview.rows} porta(s)</button>}</>}>
      <Alert>{error}</Alert>
      <p className="muted">Exporte a planilha como CSV. Ela precisa das colunas <code>placa_pon</code> (ex.: 3-4), <code>clientes_atuais</code>, <code>capacidade_total</code> e, opcional, uma coluna de CTOs separadas por vírgula. Portas e slots que faltam são criados; observações são mantidas.</p>
      <label className="btn file-btn"><Upload size={15} /> Escolher arquivo .csv
        <input type="file" accept=".csv,text/csv" hidden onChange={async (e) => { const f = e.target.files?.[0]; if (f) { const t = await f.text(); setText(t); setPreview(null) } e.target.value = '' }} />
      </label>{' '}
      {text && <button className="btn" onClick={() => send(true)}>Conferir</button>}
      {preview && (
        <>
          <p><strong>{preview.rows}</strong> porta(s) válidas{preview.rejected.length > 0 && <>, <strong className="danger-text">{preview.rejected.length}</strong> linha(s) recusadas</>}.</p>
          {preview.rejected.length > 0 && (
            <table className="table"><tbody>{preview.rejected.slice(0, 30).map((r) => <tr key={r.line}><td>linha {r.line}</td><td className="mono">{r.board}</td><td>{r.reason}</td></tr>)}</tbody></table>
          )}
        </>
      )}
    </Modal>
  )
}
