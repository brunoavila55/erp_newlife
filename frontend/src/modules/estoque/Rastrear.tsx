import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Search } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Empty, Loading, PageHeader } from '../../components/ui'
import { dateTime } from '../../util'
import { CapturePhoto, formatMac, itemCode, type Capture, type Item } from './shared'

const MOVE_LABEL: Record<string, string> = {
  COLETA: 'Coleta validada',
  RECEBIMENTO: 'Recebido no balcão',
  ENTREGA: 'Entregue ao técnico',
  DEVOLUCAO: 'Devolvido pelo técnico',
  IMPORTACAO: 'Importado da planilha',
  ENVIO: 'Enviado em remessa',
  CHEGADA: 'Chegou na remessa',
  RETORNO: 'Voltou à origem',
  AJUSTE: 'Ajuste',
}

/** Busca qualquer item por serial, MAC, ICCID ou parte do código. */
export default function Rastrear() {
  const [params, setParams] = useSearchParams()
  const [q, setQ] = useState(params.get('q') ?? '')
  const [list, setList] = useState<Item[] | null>(null)
  const [error, setError] = useState('')
  const nav = useNavigate()
  useEffect(() => {
    const term = q.trim()
    if (term.length < 3) {
      setList(null)
      return
    }
    const t = setTimeout(() => {
      setParams({ q: term }, { replace: true })
      api.get<Item[]>('/estoque/rastrear?q=' + encodeURIComponent(term)).then(setList).catch((e) => setError(errMsg(e)))
    }, 250)
    return () => clearTimeout(t)
  }, [q, setParams])
  return (
    <>
      <PageHeader title="Rastrear item" subtitle="Busca em todas as cidades por serial, MAC, ICCID ou parte do código." />
      <div className="search-input big">
        <Search size={18} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Bipe ou digite o código" autoFocus />
      </div>
      <Alert>{error}</Alert>
      {list && (list.length === 0 ? <Empty>Nada encontrado com esse código.</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>Código</th><th>Tipo</th><th>Modelo</th><th>Onde está</th><th>Desde</th></tr></thead>
            <tbody>
              {list.map((i) => (
                <tr key={i.id} onClick={() => nav(`/estoque/itens/${i.id}`)}>
                  <td className="mono">{itemCode(i)}</td>
                  <td>{i.kind === 'chip' ? 'Chip' : 'Roteador'}</td>
                  <td>{i.model}</td>
                  <td>{i.holder_label}</td>
                  <td>{dateTime(i.holder_since)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ))}
    </>
  )
}

interface ItemDetail {
  item: Item
  identifiers: { kind: string; value: string }[]
  movements: { id: number; type: string; from: string; to: string; notes: string; actor: string; created_at: string }[]
  captures: Capture[]
}

export function ItemDetalhe() {
  const { id } = useParams()
  const [d, setD] = useState<ItemDetail | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<ItemDetail>(`/estoque/itens/${id}`).then(setD).catch((e) => setError(errMsg(e)))
  }, [id])
  if (!d) return error ? <Alert>{error}</Alert> : <Loading />
  const it = d.item
  return (
    <>
      <PageHeader title={itemCode(it)} subtitle={`${it.kind === 'chip' ? 'Chip' : 'Roteador'}${it.model ? ' · ' + it.model : ''}`} />
      <div className="grid-2">
        <div className="card">
          <h2>Onde está</h2>
          <p className="big-text">{it.holder_label}</p>
          <p className="muted">desde {dateTime(it.holder_since)}</p>
          <h3>Identificadores</h3>
          <dl className="kv">
            {d.identifiers.map((x) => (
              <div key={x.kind + x.value} className="contents">
                <dt>{x.kind === 'SERIAL' ? 'Serial' : x.kind === 'BARCODE' ? 'Código de barras' : x.kind}</dt>
                <dd className="mono">{x.kind === 'MAC' ? formatMac(x.value) : x.value}</dd>
              </div>
            ))}
          </dl>
          {it.kind === 'chip' && (
            <>
              <h3>Operadora</h3>
              <dl className="kv">
                <dt>Status</dt><dd>{it.operator_status || '—'}</dd>
                <dt>Assinante</dt><dd>{it.subscriber || '—'}</dd>
                <dt>Rede</dt><dd>{it.carrier || '—'}</dd>
              </dl>
            </>
          )}
        </div>
        <div className="card">
          <h2>Histórico de custódia</h2>
          <ol className="timeline">
            {d.movements.map((m) => (
              <li key={m.id}>
                <strong>{MOVE_LABEL[m.type] ?? m.type}</strong>
                <span>{m.from ? `${m.from} → ` : ''}{m.to}</span>
                {m.notes && <span className="muted">“{m.notes}”</span>}
                <span className="muted small">{dateTime(m.created_at)} · {m.actor}</span>
              </li>
            ))}
          </ol>
        </div>
      </div>
      {d.captures.length > 0 && (
        <div className="card">
          <h2>Fotos da coleta</h2>
          <div className="photo-strip">
            {d.captures.map((c) => (
              <div key={c.id}>
                <CapturePhoto id={c.id} className="thumb-lg" />
                <span className="small muted">{c.technician} · {dateTime(c.captured_at)}{c.service_order ? ` · OS ${c.service_order}` : ''}</span>
              </div>
            ))}
          </div>
        </div>
      )}
      <Link to="/estoque/rastrear">← Rastrear outro item</Link>
    </>
  )
}
