import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Loading, PageHeader } from '../../components/ui'
import { useSession } from '../../session'
import { daysSince, dateTime, formatPhone } from '../../util'
import { CapturePhoto, itemCode, useTechnicians, type Capture, type Item } from './shared'

/** Estoque por técnico: quem está com o quê, e há quanto tempo. */
export default function Tecnicos() {
  const { cidade } = useSession()
  const { technicians, error } = useTechnicians(cidade)
  const nav = useNavigate()
  return (
    <>
      <PageHeader title="Estoque por técnico" subtitle="Itens com mais de 7 dias com o técnico aparecem em vermelho." />
      <Alert>{error}</Alert>
      {technicians.length === 0 ? <Empty>Nenhum técnico nesta cidade. Cadastre em Pessoas com a função “Técnico de campo”.</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>Técnico</th><th className="num">Roteadores</th><th className="num">Fotos sem identificação</th><th className="num">Chips</th><th className="num">Lotes abertos</th><th>Item mais antigo</th></tr></thead>
            <tbody>
              {technicians.map((t) => {
                const days = t.oldest_since ? daysSince(t.oldest_since) : null
                return (
                  <tr key={t.id} onClick={() => nav(`/estoque/tecnicos/${t.id}`)} className={t.active ? '' : 'inactive'}>
                    <td><strong>{t.name}</strong>{!t.active && <Badge kind="muted">Desativado</Badge>}</td>
                    <td className="num">{t.routers}</td>
                    <td className="num">{t.photos || <span className="muted">0</span>}</td>
                    <td className="num">{t.sims}</td>
                    <td className="num">{t.open_batches}</td>
                    <td>{days === null ? <span className="muted">—</span> : days > 7 ? <Badge kind="danger">{days} dias</Badge> : `${days} dia(s)`}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}

interface Detail {
  id: number
  name: string
  whatsapp: string
  held: Item[]
  photos: Capture[]
  delivered: { item_id: number; kind: string; code: string; model: string; type: string; city: string; received_at: string }[]
}

export function TecnicoDetalhe() {
  const { id } = useParams()
  const nav = useNavigate()
  const [d, setD] = useState<Detail | null>(null)
  const [tab, setTab] = useState<'posse' | 'entregues'>('posse')
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<Detail>(`/estoque/tecnicos/${id}`).then(setD).catch((e) => setError(errMsg(e)))
  }, [id])
  if (!d) return error ? <Alert>{error}</Alert> : <Loading />
  const receive = async () => {
    try {
      const r = await api.post<{ id: number }>('/estoque/conferencias', { technician_id: d.id })
      nav(`/estoque/conferencias/${r.id}`)
    } catch (e) {
      setError(errMsg(e))
    }
  }
  return (
    <>
      <PageHeader
        title={d.name}
        subtitle={d.whatsapp ? `WhatsApp ${formatPhone(d.whatsapp)}` : 'Sem WhatsApp cadastrado'}
        actions={<button className="btn btn-primary" onClick={receive}>Receber deste técnico</button>}
      />
      <Alert>{error}</Alert>
      <div className="segmented tabs">
        <button className={tab === 'posse' ? 'on' : ''} onClick={() => setTab('posse')}>Em posse ({d.held.length + d.photos.length})</button>
        <button className={tab === 'entregues' ? 'on' : ''} onClick={() => setTab('entregues')}>Já entregues</button>
      </div>
      {tab === 'posse' && (
        <>
          {d.held.length === 0 && d.photos.length === 0 && <Empty>Nada com este técnico agora.</Empty>}
          {d.held.length > 0 && (
            <div className="card flush">
              <table className="table clickable">
                <thead><tr><th>Código</th><th>Tipo</th><th>Modelo</th><th>Com ele desde</th></tr></thead>
                <tbody>
                  {d.held.map((i) => {
                    const days = daysSince(i.holder_since)
                    return (
                      <tr key={i.id} onClick={() => nav(`/estoque/itens/${i.id}`)}>
                        <td className="mono">{itemCode(i)}</td>
                        <td>{i.kind === 'chip' ? 'Chip' : 'Roteador'}</td>
                        <td>{i.model || <span className="muted">—</span>}</td>
                        <td>{dateTime(i.holder_since)} {i.kind === 'roteador' && days > 7 && <Badge kind="danger">{days} dias</Badge>}</td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          )}
          {d.photos.length > 0 && (
            <div className="card">
              <h2>Fotos sem identificação</h2>
              <div className="photo-strip">
                {d.photos.map((p) => (
                  <div key={p.id}><CapturePhoto id={p.id} className="thumb-lg" /><span className="small muted">{dateTime(p.captured_at)}</span></div>
                ))}
              </div>
            </div>
          )}
        </>
      )}
      {tab === 'entregues' && (
        d.delivered.length === 0 ? <Empty>Nenhuma entrega registrada.</Empty> : (
          <div className="card flush">
            <table className="table clickable">
              <thead><tr><th>Código</th><th>Modelo</th><th>Como</th><th>Onde</th><th>Quando</th></tr></thead>
              <tbody>
                {d.delivered.map((x, i) => (
                  <tr key={i} onClick={() => nav(`/estoque/itens/${x.item_id}`)}>
                    <td className="mono">{x.code}</td>
                    <td>{x.model}</td>
                    <td>{x.type === 'RECEBIMENTO' ? 'Conferido no balcão' : x.type === 'DEVOLUCAO' ? 'Devolução de chip' : x.type}</td>
                    <td>{x.city}</td>
                    <td>{dateTime(x.received_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      )}
      <Link to="/estoque/tecnicos">← Todos os técnicos</Link>
    </>
  )
}
