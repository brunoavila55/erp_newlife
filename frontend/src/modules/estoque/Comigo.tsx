import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { PackageCheck } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Loading, Modal } from '../../components/ui'
import { daysSince, dateTime } from '../../util'
import { CAPTURE_LABEL, CapturePhoto, itemCode, newKey, pad4, type Capture, type Item } from './shared'

interface Holdings {
  items: (Item & { batch_number: number | null })[]
  photos: (Capture & { batch_number: number | null })[]
}

interface BatchLine {
  item_id: number | null
  capture_id: number | null
  code: string
  model: string
  received: boolean
}

interface Batch {
  id: number
  number: number
  status: 'ENVIADO' | 'CONFERINDO' | 'ENCERRADO' | 'CANCELADO'
  created_at: string
  finished_at: string | null
  items: number
  photos: number
  received: number
  lines: BatchLine[]
}

const BATCH_LABEL: Record<Batch['status'], [string, 'info' | 'warn' | 'ok' | 'muted']> = {
  ENVIADO: ['Aguardando o estoque', 'info'],
  CONFERINDO: ['Em conferência', 'warn'],
  ENCERRADO: ['Conferido', 'ok'],
  CANCELADO: ['Cancelado', 'muted'],
}

/** Tela "Comigo": o que está sob responsabilidade do técnico e os lotes. */
export default function Comigo() {
  const [tab, setTab] = useState<'equip' | 'chips' | 'lotes'>('equip')
  const [data, setData] = useState<Holdings | null>(null)
  const [batches, setBatches] = useState<Batch[] | null>(null)
  const [selItems, setSelItems] = useState<number[]>([])
  const [selPhotos, setSelPhotos] = useState<number[]>([])
  const [error, setError] = useState('')
  const [created, setCreated] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)

  const load = () => {
    api.get<Holdings>('/estoque/comigo').then(setData).catch((e) => setError(errMsg(e)))
    api.get<Batch[]>('/estoque/meus-lotes').then(setBatches).catch(() => {})
  }
  useEffect(load, [])

  if (!data) return error ? <Alert>{error}</Alert> : <Loading />
  const routers = data.items.filter((i) => i.kind === 'roteador')
  const chips = data.items.filter((i) => i.kind === 'chip')
  const free = routers.filter((r) => !r.batch_number)
  const freePhotos = data.photos.filter((p) => !p.batch_number)
  const total = selItems.length + selPhotos.length
  const allSelected = total > 0 && total === free.length + freePhotos.length

  const toggle = (list: number[], set: (v: number[]) => void, id: number) => set(list.includes(id) ? list.filter((x) => x !== id) : [...list, id])

  const createBatch = async () => {
    setBusy(true)
    setError('')
    try {
      const b = await api.post<{ number: number }>('/estoque/lotes', { item_ids: selItems, capture_ids: selPhotos, client_key: newKey() })
      setCreated(b.number)
      setSelItems([])
      setSelPhotos([])
      load()
    } catch (e) {
      setError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <div className="mobile-page">
      <div className="page-header">
        <div>
          <h1>Comigo</h1>
          <p className="muted">{routers.length} equipamento(s), {data.photos.length} foto(s) sem identificação, {chips.length} chip(s).</p>
        </div>
      </div>
      <div className="segmented full tabs">
        <button className={tab === 'equip' ? 'on' : ''} onClick={() => setTab('equip')}>Equipamentos</button>
        <button className={tab === 'chips' ? 'on' : ''} onClick={() => setTab('chips')}>Chips ({chips.length})</button>
        <button className={tab === 'lotes' ? 'on' : ''} onClick={() => setTab('lotes')}>Lotes</button>
      </div>
      <Alert>{error}</Alert>

      {tab === 'equip' && (
        <>
          {routers.length === 0 && data.photos.length === 0 ? (
            <Empty>
              Nada com você agora. As fotos enviadas em <Link to="/estoque/coleta">Coletar</Link> aparecem aqui.
            </Empty>
          ) : (
            <>
              <p className="muted small">
                Marque o que vai entregar no balcão e toque em <strong>Montar lote</strong>. O que já está em um lote aberto aparece com o número.
              </p>
              {free.length + freePhotos.length > 1 && (
                <label className="check select-all">
                  <input
                    type="checkbox"
                    checked={allSelected}
                    onChange={(e) => {
                      setSelItems(e.target.checked ? free.map((i) => i.id) : [])
                      setSelPhotos(e.target.checked ? freePhotos.map((p) => p.id) : [])
                    }}
                  />
                  Selecionar tudo que não está em lote
                </label>
              )}
              <div className="holding-list">
                {routers.map((it) => {
                  const days = daysSince(it.holder_since)
                  return (
                    <label key={'i' + it.id} className={'holding' + (it.batch_number ? ' locked' : '') + (selItems.includes(it.id) ? ' selected' : '')}>
                      <input type="checkbox" disabled={!!it.batch_number} checked={selItems.includes(it.id)} onChange={() => toggle(selItems, setSelItems, it.id)} />
                      <div>
                        <strong className="mono">{itemCode(it)}</strong>
                        <div className="muted small">{it.model || 'Roteador'} · com você há {days} dia(s)</div>
                      </div>
                      {it.batch_number ? <Badge kind="info">Lote {pad4(it.batch_number)}</Badge> : days > 7 ? <Badge kind="danger">+7 dias</Badge> : null}
                    </label>
                  )
                })}
                {data.photos.map((p) => (
                  <label key={'p' + p.id} className={'holding' + (p.batch_number ? ' locked' : '') + (selPhotos.includes(p.id) ? ' selected' : '')}>
                    <input type="checkbox" disabled={!!p.batch_number} checked={selPhotos.includes(p.id)} onChange={() => toggle(selPhotos, setSelPhotos, p.id)} />
                    <CapturePhoto id={p.id} className="thumb" />
                    <div>
                      <strong>{p.typed_code || p.barcode_code || 'Foto sem identificação'}</strong>
                      <div className="muted small">{dateTime(p.captured_at)}{p.service_order ? ` · OS ${p.service_order}` : ''}</div>
                    </div>
                    {p.batch_number ? <Badge kind="info">Lote {pad4(p.batch_number)}</Badge> : <Badge kind={CAPTURE_LABEL[p.status][1]}>{CAPTURE_LABEL[p.status][0]}</Badge>}
                  </label>
                ))}
              </div>
              <div className="sticky-action">
                <button className="btn btn-primary btn-lg btn-block" disabled={total === 0 || busy} onClick={createBatch}>
                  <PackageCheck size={18} /> {total === 0 ? 'Marque o que vai entregar' : `Montar lote com ${total} item(ns)`}
                </button>
              </div>
            </>
          )}
        </>
      )}

      {tab === 'chips' && (
        chips.length === 0 ? (
          <Empty>Nenhum chip com você.</Empty>
        ) : (
          <div className="card flush">
            <table className="table">
              <thead><tr><th>ICCID</th><th>Desde</th></tr></thead>
              <tbody>
                {chips.map((c) => (
                  <tr key={c.id}><td className="mono">{c.iccid}</td><td>{dateTime(c.holder_since)}</td></tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      )}

      {tab === 'lotes' && (
        !batches ? <Loading /> : batches.length === 0 ? <Empty>Você ainda não montou nenhum lote.</Empty> : (
          <div className="batch-list">
            {batches.map((b) => (
              <details key={b.id} className="card batch-card">
                <summary>
                  <span className="batch-number">Lote {pad4(b.number)}</span>
                  <Badge kind={BATCH_LABEL[b.status][1]}>{BATCH_LABEL[b.status][0]}</Badge>
                  <span className="muted small">{dateTime(b.created_at)} · {b.lines.length} item(ns)</span>
                </summary>
                <ul className="plain-list">
                  {b.lines.map((l, i) => (
                    <li key={i}>
                      <span className="mono">{l.code}</span> {l.model && <span className="muted">· {l.model}</span>}
                      {b.status === 'ENCERRADO' && (l.received ? <Badge kind="ok">Recebido</Badge> : <Badge kind="warn">Continua com você</Badge>)}
                    </li>
                  ))}
                </ul>
                {b.status === 'ENVIADO' && (
                  <button
                    className="btn btn-sm btn-danger-ghost"
                    onClick={async () => {
                      if (!confirm(`Cancelar o lote ${pad4(b.number)}? Os itens voltam a ficar livres para outro lote.`)) return
                      try {
                        await api.post(`/estoque/lotes/${b.id}/cancelar`)
                        load()
                      } catch (e) {
                        setError(errMsg(e))
                      }
                    }}
                  >
                    Cancelar lote
                  </button>
                )}
              </details>
            ))}
          </div>
        )
      )}

      {created && (
        <Modal title="Lote montado" onClose={() => setCreated(null)} footer={<button className="btn btn-primary" onClick={() => setCreated(null)}>Entendi</button>}>
          <div className="big-number">Lote {pad4(created)}</div>
          <p className="center">Entregue a pilha no balcão do estoque e informe este número. Cada equipamento só sai da sua responsabilidade quando o estoque bipar.</p>
        </Modal>
      )}
    </div>
  )
}
