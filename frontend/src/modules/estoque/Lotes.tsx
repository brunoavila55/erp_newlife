import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Search } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { useSession } from '../../session'
import { dateTime } from '../../util'
import { pad4, useTechnicians } from './shared'

interface Batch {
  id: number
  number: number
  technician_id: number
  technician: string
  status: 'ENVIADO' | 'CONFERINDO'
  created_at: string
  items: number
  photos: number
  receipt_id: number | null
}

interface Receipt {
  id: number
  technician: string
  clerk: string
  batch_number: number | null
  opened_at: string
  closed_at: string | null
  closing_reason: string
  expected: number
  confirmed: number
}

/** Fila de lotes enviados pelos técnicos e as conferências (comprovantes). */
export default function Lotes() {
  const { cidade } = useSession()
  const nav = useNavigate()
  const [tab, setTab] = useState<'fila' | 'comprovantes'>('fila')
  const [q, setQ] = useState('')
  const [list, setList] = useState<Batch[] | null>(null)
  const [receipts, setReceipts] = useState<Receipt[] | null>(null)
  const [error, setError] = useState('')
  const [pickTech, setPickTech] = useState(false)
  const { technicians } = useTechnicians(cidade)

  useEffect(() => {
    const t = setTimeout(() => {
      api.get<Batch[]>('/estoque/lotes?q=' + encodeURIComponent(q)).then(setList).catch((e) => setError(errMsg(e)))
    }, 200)
    return () => clearTimeout(t)
  }, [q, cidade])
  useEffect(() => {
    if (tab === 'comprovantes') api.get<Receipt[]>('/estoque/conferencias').then(setReceipts).catch((e) => setError(errMsg(e)))
  }, [tab, cidade])

  const open = async (body: { batch_id?: number; technician_id?: number }) => {
    setError('')
    try {
      const r = await api.post<{ id: number }>('/estoque/conferencias', body)
      nav(`/estoque/conferencias/${r.id}`)
    } catch (e) {
      setError(errMsg(e))
    }
  }

  return (
    <>
      <PageHeader
        title="Lotes para conferir"
        subtitle="Abra o lote que o técnico entregou e bipe cada equipamento."
        actions={<button className="btn" onClick={() => setPickTech(true)}>Receber sem lote</button>}
      />
      <div className="segmented tabs">
        <button className={tab === 'fila' ? 'on' : ''} onClick={() => setTab('fila')}>Fila</button>
        <button className={tab === 'comprovantes' ? 'on' : ''} onClick={() => setTab('comprovantes')}>Conferências e comprovantes</button>
      </div>
      <Alert>{error}</Alert>
      {tab === 'fila' && (
        <>
          <div className="filters">
            <div className="search-input">
              <Search size={15} />
              <input placeholder="Número do lote ou nome do técnico" value={q} onChange={(e) => setQ(e.target.value)} autoFocus />
            </div>
          </div>
          {!list ? <Loading /> : list.length === 0 ? (
            <Empty>{q ? 'Nenhum lote encontrado.' : 'Nenhum lote aguardando. Quando um técnico montar um lote, ele aparece aqui.'}</Empty>
          ) : (
            <div className="card flush">
              <table className="table clickable">
                <thead><tr><th>Lote</th><th>Técnico</th><th>Itens</th><th>Enviado em</th><th /></tr></thead>
                <tbody>
                  {list.map((b) => (
                    <tr key={b.id} onClick={() => open({ batch_id: b.id })}>
                      <td><strong className="batch-number">{pad4(b.number)}</strong></td>
                      <td>{b.technician}</td>
                      <td>{b.items} equipamento(s){b.photos > 0 && <span className="muted"> + {b.photos} foto(s) sem identificação</span>}</td>
                      <td>{dateTime(b.created_at)}</td>
                      <td className="num">
                        {b.status === 'CONFERINDO' ? <Badge kind="warn">Em conferência</Badge> : <button className="btn btn-sm btn-primary">Conferir</button>}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
      {tab === 'comprovantes' && (
        !receipts ? <Loading /> : receipts.length === 0 ? <Empty>Nenhuma conferência ainda.</Empty> : (
          <div className="card flush">
            <table className="table clickable">
              <thead><tr><th>Técnico</th><th>Lote</th><th>Recebidos</th><th>Aberta em</th><th>Situação</th></tr></thead>
              <tbody>
                {receipts.map((r) => (
                  <tr key={r.id} onClick={() => nav(`/estoque/conferencias/${r.id}`)}>
                    <td>{r.technician}<div className="muted small">por {r.clerk}</div></td>
                    <td>{r.batch_number ? pad4(r.batch_number) : <span className="muted">sem lote</span>}</td>
                    <td>{r.confirmed} de {r.expected}</td>
                    <td>{dateTime(r.opened_at)}</td>
                    <td>{r.closed_at ? <Badge kind="ok">Encerrada</Badge> : <Badge kind="warn">Aberta</Badge>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      )}
      {pickTech && (
        <PickTech technicians={technicians} onClose={() => setPickTech(false)} onPick={(id) => open({ technician_id: id })} />
      )}
    </>
  )
}

function PickTech({ technicians, onClose, onPick }: { technicians: { id: number; name: string; routers: number; active: boolean }[]; onClose: () => void; onPick: (id: number) => void }) {
  const [id, setId] = useState(0)
  return (
    <Modal
      title="Receber sem lote"
      onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" disabled={!id} onClick={() => onPick(id)}>Abrir conferência</button></>}
    >
      <p className="muted">Use quando o técnico trouxe equipamentos sem montar lote. A conferência espera tudo que está com ele.</p>
      <Field label="Técnico">
        <select value={id} onChange={(e) => setId(Number(e.target.value))} autoFocus>
          <option value={0}>Escolha…</option>
          {technicians.filter((t) => t.active).map((t) => <option key={t.id} value={t.id}>{t.name} ({t.routers} roteador(es))</option>)}
        </select>
      </Field>
    </Modal>
  )
}
