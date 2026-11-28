import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Copy, Plus, Printer, X } from 'lucide-react'
import { api, ApiError, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { useSession } from '../../session'
import { dateTime } from '../../util'
import { beep, itemCode, newKey, pad4, ScanInput, type Item } from './shared'

interface Shipment {
  id: number
  number: number
  from_city_id: number
  from_city: string
  to_city_id: number
  to_city: string
  sender: string
  notes: string
  created_at: string
  total: number
  pending: number
  received: number
  returned: number
}

export default function Remessas() {
  const { cidade } = useSession()
  const [params, setParams] = useSearchParams()
  const filter = params.get('filtro') ?? ''
  const [list, setList] = useState<Shipment[] | null>(null)
  const [error, setError] = useState('')
  const nav = useNavigate()
  useEffect(() => {
    setList(null)
    api.get<Shipment[]>('/estoque/remessas?filtro=' + filter).then(setList).catch((e) => setError(errMsg(e)))
  }, [filter, cidade])
  return (
    <>
      <PageHeader
        title="Remessas entre cidades"
        subtitle="Itens enviados saem do estoque na hora e só entram no destino quando forem bipados lá."
        actions={<Link className="btn btn-primary" to="/estoque/remessas/nova"><Plus size={16} /> Nova remessa</Link>}
      />
      <div className="segmented tabs">
        {[['', 'Todas'], ['receber', 'A receber'], ['transito', 'Em trânsito'], ['enviadas', 'Enviadas daqui']].map(([k, l]) => (
          <button key={k} className={filter === k ? 'on' : ''} onClick={() => setParams(k ? { filtro: k } : {})}>{l}</button>
        ))}
      </div>
      <Alert>{error}</Alert>
      {!list ? <Loading /> : list.length === 0 ? <Empty>Nenhuma remessa aqui.</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>Remessa</th><th>De → Para</th><th className="num">Itens</th><th>Situação</th><th>Enviada</th></tr></thead>
            <tbody>
              {list.map((s) => (
                <tr key={s.id} onClick={() => nav(`/estoque/remessas/${s.id}`)}>
                  <td><strong>{pad4(s.number)}</strong></td>
                  <td>{s.from_city} → {s.to_city}</td>
                  <td className="num">{s.total}</td>
                  <td>
                    {s.pending > 0 ? <Badge kind="warn">{s.pending} em trânsito</Badge> : <Badge kind="ok">Concluída</Badge>}
                    {s.returned > 0 && <Badge kind="muted">{s.returned} voltaram</Badge>}
                  </td>
                  <td>{dateTime(s.created_at)} · {s.sender}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}

export function NovaRemessa() {
  const { ctx, cidade } = useSession()
  const nav = useNavigate()
  const [to, setTo] = useState(0)
  const [list, setList] = useState<Item[]>([])
  const [bad, setBad] = useState<Record<number, string>>({})
  const [notes, setNotes] = useState('')
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [key] = useState(newKey())
  const destinations = ctx?.cidades.filter((c) => c.id !== cidade) ?? []
  const origin = ctx?.cidades.find((c) => c.id === cidade)?.name

  const scan = async (code: string) => {
    const res = await api.post<{ ok: boolean; message?: string; item?: Item }>('/estoque/remessas/conferir', { code })
      .catch((e) => ({ ok: false, message: errMsg(e) } as { ok: boolean; message?: string; item?: Item }))
    if (!res.ok || !res.item) {
      beep('error')
      setMsg({ ok: false, text: `${code}: ${res.message}` })
      return
    }
    if (list.some((x) => x.id === res.item!.id)) {
      beep('warn')
      setMsg({ ok: false, text: `${itemCode(res.item)} já está na caixa.` })
      return
    }
    beep('ok')
    setList([res.item, ...list])
    setMsg({ ok: true, text: `${itemCode(res.item)} adicionado.` })
  }

  const send = async () => {
    if (!to || list.length === 0) return
    setBusy(true)
    setError('')
    try {
      const r = await api.post<{ id: number }>('/estoque/remessas', { to_city_id: to, item_ids: list.map((i) => i.id), notes, client_key: key })
      nav(`/estoque/remessas/${r.id}?romaneio=1`)
    } catch (e) {
      if (e instanceof ApiError && Array.isArray(e.details)) {
        const m: Record<number, string> = {}
        for (const d of e.details as { item_id: number; message: string }[]) m[d.item_id] = d.message
        setBad(m)
      }
      setError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey && e.key === 'Enter') {
        e.preventDefault()
        send()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  const chips = list.filter((i) => i.kind === 'chip').length
  return (
    <>
      <PageHeader title="Nova remessa" subtitle={`Saindo de ${origin}. Bipe o ICCID dos chips e o serial ou MAC dos roteadores.`} />
      <div className="card">
        <div className="form-grid">
          <Field label="Destino">
            <select value={to} onChange={(e) => setTo(Number(e.target.value))}>
              <option value={0}>Escolha a cidade…</option>
              {destinations.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
            </select>
          </Field>
          <Field label="Observação (opcional)">
            <input value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Ex.: caixa 2 de 3" />
          </Field>
        </div>
        <ScanInput onScan={scan} label="Bipe cada item que vai na caixa" />
        {msg && <div className={'scan-result small-result tone-' + (msg.ok ? 'ok' : 'error')}>{msg.text}</div>}
      </div>
      <Alert>{error}</Alert>
      {list.length > 0 && (
        <div className="card flush">
          <div className="card-head pad-h">
            <h2>{list.length} item(ns): {list.length - chips} roteador(es), {chips} chip(s)</h2>
            <button className="btn btn-primary" disabled={!to || busy} onClick={send}>
              {to ? `Enviar para ${destinations.find((c) => c.id === to)?.name}` : 'Escolha o destino'} <kbd>Ctrl+Enter</kbd>
            </button>
          </div>
          <ul className="desk-list">
            {list.map((i) => (
              <li key={i.id} className={bad[i.id] ? 'bad' : ''}>
                <span className="mono">{itemCode(i)}</span>
                <span className="muted">{i.kind === 'chip' ? 'Chip' : i.model || 'Roteador'}</span>
                {bad[i.id] && <span className="danger-text small">{bad[i.id]}</span>}
                <button className="icon-btn" aria-label="Remover" onClick={() => setList(list.filter((x) => x.id !== i.id))}><X size={15} /></button>
              </li>
            ))}
          </ul>
        </div>
      )}
    </>
  )
}

interface Detail {
  shipment: Shipment
  items: (Item & { state: 'em_transito' | 'recebido' | 'retornado' })[]
  events: { kind: string; actor: string; notes: string; count: number; created_at: string }[]
}

const STATE: Record<string, [string, 'warn' | 'ok' | 'muted']> = {
  em_transito: ['Em trânsito', 'warn'],
  recebido: ['Recebido', 'ok'],
  retornado: ['Voltou à origem', 'muted'],
}

export function RemessaDetalhe() {
  const { id } = useParams()
  const [params] = useSearchParams()
  const { cidade } = useSession()
  const [d, setD] = useState<Detail | null>(null)
  const [error, setError] = useState('')
  const [checked, setChecked] = useState<number[]>([])
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null)
  const [returning, setReturning] = useState(false)
  const [copied, setCopied] = useState(false)
  const [key, setKey] = useState(newKey())

  const load = useCallback(() => {
    api.get<Detail>(`/estoque/remessas/${id}`).then(setD).catch((e) => setError(errMsg(e)))
  }, [id])
  useEffect(load, [load, cidade])

  if (!d) return error ? <Alert>{error}</Alert> : <Loading />
  const s = d.shipment
  const isDest = cidade === s.to_city_id
  const isOrigin = cidade === s.from_city_id
  const pending = d.items.filter((i) => i.state === 'em_transito')
  const romaneio = [
    `*Romaneio — remessa ${pad4(s.number)}*`,
    `${s.from_city} → ${s.to_city}`,
    `Enviada por ${s.sender} em ${dateTime(s.created_at)}`,
    s.notes ? `Obs.: ${s.notes}` : '',
    '',
    ...d.items.map((i) => `• ${i.kind === 'chip' ? 'Chip' : 'Roteador'} ${itemCode(i)}${i.model ? ` (${i.model})` : ''}`),
    '',
    `Total: ${d.items.length} item(ns)`,
  ].filter((l, i, a) => l !== '' || a[i - 1] !== '').join('\n')

  const scan = async (code: string) => {
    const res = await api.post<{ ok: boolean; message?: string; item?: Item }>('/estoque/remessas/conferir', { code, shipment_id: s.id })
      .catch((e) => ({ ok: false, message: errMsg(e) } as { ok: boolean; message?: string; item?: Item }))
    if (!res.ok || !res.item) {
      beep('error')
      setMsg({ ok: false, text: `${code}: ${res.message}` })
      return
    }
    if (checked.includes(res.item.id)) {
      beep('warn')
      setMsg({ ok: false, text: `${itemCode(res.item)} já foi bipado.` })
      return
    }
    beep('ok')
    setChecked([...checked, res.item.id])
    setMsg({ ok: true, text: `${itemCode(res.item)} conferido.` })
  }

  const receive = async () => {
    try {
      await api.post(`/estoque/remessas/${s.id}/chegada`, { item_ids: checked, client_key: key })
      setChecked([])
      setKey(newKey())
      setMsg({ ok: true, text: `${checked.length} item(ns) entraram no estoque de ${s.to_city}.` })
      load()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  return (
    <>
      <PageHeader
        title={`Remessa ${pad4(s.number)}`}
        subtitle={`${s.from_city} → ${s.to_city} · enviada por ${s.sender} em ${dateTime(s.created_at)}`}
        actions={
          <>
            <button className="btn" onClick={() => navigator.clipboard.writeText(romaneio).then(() => setCopied(true))}><Copy size={15} /> {copied ? 'Copiado' : 'Copiar romaneio'}</button>
            <button className="btn" onClick={() => window.print()}><Printer size={15} /> Imprimir</button>
          </>
        }
      />
      {params.get('romaneio') && <Alert kind="success">Remessa registrada. Os itens já saíram do estoque de {s.from_city}. Coloque o romaneio na caixa.</Alert>}
      <Alert>{error}</Alert>
      {s.notes && <p className="muted">Observação: {s.notes}</p>}

      {isDest && pending.length > 0 && (
        <div className="card no-print">
          <h2>Conferir chegada</h2>
          <p className="muted">Bipe cada item que chegou. Só os bipados entram no estoque; os outros continuam em trânsito e podem ser conferidos depois.</p>
          <ScanInput onScan={scan} />
          {msg && <div className={'scan-result small-result tone-' + (msg.ok ? 'ok' : 'error')}>{msg.text}</div>}
          {checked.length > 0 && (
            <button className="btn btn-primary" onClick={receive}>Confirmar chegada de {checked.length} de {pending.length} item(ns)</button>
          )}
        </div>
      )}
      {isOrigin && pending.length > 0 && (
        <div className="card no-print">
          <div className="row-between">
            <p className="muted">Se a caixa foi extraviada ou enviada por engano, traga os {pending.length} item(ns) pendentes de volta ao estoque de {s.from_city}.</p>
            <button className="btn btn-danger-ghost" onClick={() => setReturning(true)}>Trazer pendentes de volta</button>
          </div>
        </div>
      )}

      <div className="card flush print-area">
        <pre className="print-only">{romaneio}</pre>
        <table className="table">
          <thead><tr><th>Item</th><th>Tipo</th><th>Situação</th></tr></thead>
          <tbody>
            {d.items.map((i) => (
              <tr key={i.id} className={checked.includes(i.id) ? 'highlight' : ''}>
                <td className="mono">{itemCode(i)}</td>
                <td>{i.kind === 'chip' ? 'Chip' : i.model || 'Roteador'}</td>
                <td>{checked.includes(i.id) ? <Badge kind="info">Bipado</Badge> : <Badge kind={STATE[i.state][1]}>{STATE[i.state][0]}</Badge>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {d.events.length > 0 && (
        <div className="card">
          <h2>Histórico</h2>
          <ul className="plain-list">
            {d.events.map((e, i) => (
              <li key={i}>
                {dateTime(e.created_at)} · {e.kind === 'CHEGADA' ? `${e.count} item(ns) recebido(s)` : `${e.count} item(ns) voltaram à origem`} por {e.actor}
                {e.notes && <span className="muted"> — {e.notes}</span>}
              </li>
            ))}
          </ul>
        </div>
      )}
      {returning && <ReturnModal id={s.id} onClose={() => setReturning(false)} onDone={() => { setReturning(false); load() }} />}
      <Link to="/estoque/remessas" className="no-print">← Todas as remessas</Link>
    </>
  )
}

function ReturnModal({ id, onClose, onDone }: { id: number; onClose: () => void; onDone: () => void }) {
  const [notes, setNotes] = useState('')
  const [error, setError] = useState('')
  const [key] = useState(newKey())
  return (
    <Modal
      title="Trazer pendentes de volta"
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button
            className="btn btn-danger"
            disabled={!notes.trim()}
            onClick={() => api.post(`/estoque/remessas/${id}/retorno`, { notes, client_key: key }).then(onDone).catch((e) => setError(errMsg(e)))}
          >
            Trazer de volta
          </button>
        </>
      }
    >
      <Alert>{error}</Alert>
      <Field label="Motivo (obrigatório)">
        <textarea rows={3} value={notes} onChange={(e) => setNotes(e.target.value)} autoFocus placeholder="Ex.: caixa extraviada no transporte" />
      </Field>
    </Modal>
  )
}
