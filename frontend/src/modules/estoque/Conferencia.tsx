import { useCallback, useEffect, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { Copy, MessageCircle } from 'lucide-react'
import { api, ApiError, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal } from '../../components/ui'
import { dateTime, waLink } from '../../util'
import { beep, CapturePhoto, itemCode, pad4, ScanInput, type Capture, type Item } from './shared'

interface Inspection {
  fonte?: boolean
  cabos?: boolean
  estado?: 'bom' | 'avariado' | 'sucata'
  obs?: string
}

interface Line extends Item {
  expected: boolean
  confirmed_at: string | null
  inspection: Inspection
}

interface Scan {
  id: number
  value: string
  result: string
  item_id: number | null
  resolved: boolean
  created_at: string
}

interface ReceiptData {
  receipt: {
    id: number
    technician_id: number
    technician: string
    technician_whatsapp: string
    city: string
    clerk: string
    batch_id: number | null
    batch_number: number | null
    opened_at: string
    closed_at: string | null
    closing_reason: string
  }
  items: Line[]
  scans: Scan[]
  photos: Capture[]
}

interface ScanResult {
  scan_id: number
  result: string
  message: string
  item?: Item
}

const RESULT_TONE: Record<string, 'ok' | 'warn' | 'error'> = {
  RECEBIDO: 'ok',
  IDENTIFICADO_PELA_FOTO: 'ok',
  REPETIDO: 'warn',
  FORA_DO_LOTE: 'warn',
}

const RESULT_LABEL: Record<string, string> = {
  RECEBIDO: 'Recebido',
  REPETIDO: 'Repetido',
  FORA_DO_LOTE: 'Fora do lote',
  DESCONHECIDO: 'Não cadastrado',
  AMBIGUO: 'Código ambíguo',
  OUTRO_TECNICO: 'De outro técnico',
  JA_NO_ESTOQUE: 'Já está no estoque',
  IDENTIFICADO_PELA_FOTO: 'Identificado pela foto',
}

const ESTADO_LABEL = { bom: 'Bom', avariado: 'Avariado', sucata: 'Sucata' }

function inspectionNote(i: Inspection) {
  const parts: string[] = []
  if (i.fonte === false) parts.push('sem fonte')
  if (i.cabos === false) parts.push('sem cabos')
  if (i.estado && i.estado !== 'bom') parts.push(ESTADO_LABEL[i.estado].toLowerCase())
  if (i.obs) parts.push(i.obs)
  return parts.join(', ')
}

export function receiptText(d: ReceiptData) {
  const r = d.receipt
  const received = d.items.filter((i) => i.confirmed_at)
  const missing = d.items.filter((i) => !i.confirmed_at)
  const occ = d.scans.filter((s) => !s.resolved)
  const lines = [
    '*Comprovante de devolução — New Life*',
    `Técnico: ${r.technician}`,
    `Conferido por ${r.clerk} em ${dateTime(r.closed_at ?? r.opened_at)} (${r.city})`,
    r.batch_number ? `Lote ${pad4(r.batch_number)}` : 'Recebimento sem lote',
    '',
    `*Recebidos (${received.length}):*`,
    ...received.map((i) => {
      const note = inspectionNote(i.inspection)
      return `• ${itemCode(i)}${i.model ? ` (${i.model})` : ''}${note ? ` — ${note}` : ''}`
    }),
  ]
  if (missing.length) lines.push('', `*Continuam com você (${missing.length}):*`, ...missing.map((i) => `• ${itemCode(i)}`))
  if (d.photos.length) lines.push('', `*Fotos sem identificação (${d.photos.length})* continuam pendentes.`)
  if (occ.length) lines.push('', `*Ocorrências (${occ.length}):*`, ...occ.map((s) => `• ${s.value}: ${RESULT_LABEL[s.result] ?? s.result}`))
  if (r.closing_reason) lines.push('', `Observação: ${r.closing_reason}`)
  return lines.join('\n')
}

export default function Conferencia() {
  const { id } = useParams()
  const [data, setData] = useState<ReceiptData | null>(null)
  const [error, setError] = useState('')
  const [last, setLast] = useState<ScanResult | null>(null)
  const [identify, setIdentify] = useState<{ scanId: number; value: string } | null>(null)
  const [closing, setClosing] = useState(false)

  const load = useCallback(() => {
    api.get<ReceiptData>(`/estoque/conferencias/${id}`).then(setData).catch((e) => setError(errMsg(e)))
  }, [id])
  useEffect(load, [load])

  if (!data) return error ? <Alert>{error}</Alert> : <Loading />
  const r = data.receipt
  if (r.closed_at) return <ReceiptSummary data={data} />

  const received = data.items.filter((i) => i.confirmed_at)
  const missing = data.items.filter((i) => !i.confirmed_at)
  const occurrences = data.scans.filter((s) => !s.resolved)

  const scan = async (value: string) => {
    setError('')
    try {
      const res = await api.post<ScanResult>(`/estoque/conferencias/${id}/bipe`, { value })
      setLast(res)
      beep(RESULT_TONE[res.result] ?? 'error')
      load()
    } catch (e) {
      beep('error')
      setError(errMsg(e))
    }
  }

  const include = async (s: Scan) => {
    try {
      await api.post(`/estoque/conferencias/${id}/incluir`, { item_id: s.item_id, scan_id: s.id })
      beep('ok')
      load()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  const inspect = async (it: Line, patch: Inspection) => {
    const next = { fonte: true, cabos: true, estado: 'bom' as const, obs: '', ...it.inspection, ...patch }
    setData({ ...data, items: data.items.map((x) => (x.id === it.id ? { ...x, inspection: next } : x)) })
    try {
      await api.put(`/estoque/conferencias/${id}/itens/${it.id}`, next)
    } catch (e) {
      setError(errMsg(e))
      load()
    }
  }

  return (
    <>
      <div className="page-header">
        <div>
          <h1>{r.technician}</h1>
          <p className="muted">
            {r.batch_number ? `Lote ${pad4(r.batch_number)}` : 'Recebimento sem lote'} · aberta em {dateTime(r.opened_at)} por {r.clerk}
          </p>
        </div>
        <button className="btn btn-primary" onClick={() => setClosing(true)}>Encerrar conferência</button>
      </div>

      <div className="counters">
        <div><span>Previstos</span><strong>{data.items.length}</strong></div>
        <div className="ok"><span>Recebidos</span><strong>{received.length}</strong></div>
        <div className={missing.length ? 'warn' : ''}><span>Faltando</span><strong>{missing.length}</strong></div>
        <div className={occurrences.length ? 'danger' : ''}><span>Ocorrências</span><strong>{occurrences.length}</strong></div>
        {data.photos.length > 0 && <div className="warn"><span>Fotos sem identificação</span><strong>{data.photos.length}</strong></div>}
      </div>

      <div className="desk">
        <ScanInput onScan={scan} label="Bipe o serial ou o MAC de cada equipamento" />
        {last && (
          <div className={'scan-result tone-' + (RESULT_TONE[last.result] ?? 'error')} role="status" aria-live="polite">
            <strong>{RESULT_LABEL[last.result] ?? last.result}</strong>
            {last.item && <span className="mono">{itemCode(last.item)}{last.item.model ? ` · ${last.item.model}` : ''}</span>}
            <span>{last.message}</span>
            {last.result === 'FORA_DO_LOTE' && last.item && (
              <button className="btn btn-sm btn-primary" onClick={() => include({ id: last.scan_id, item_id: last.item!.id } as Scan)}>Incluir e receber</button>
            )}
            {last.result === 'DESCONHECIDO' && data.photos.length > 0 && (
              <button className="btn btn-sm" onClick={() => setIdentify({ scanId: last.scan_id, value: (data.scans.find((s) => s.id === last.scan_id)?.value ?? '') })}>
                Identificar pela foto
              </button>
            )}
          </div>
        )}
        <Alert>{error}</Alert>
      </div>

      <div className="grid-2 desk-lists">
        <div className="card flush">
          <h2 className="pad-h">Faltando ({missing.length})</h2>
          {missing.length === 0 ? <div className="empty">Tudo que era esperado foi recebido.</div> : (
            <ul className="desk-list">
              {missing.map((i) => (
                <li key={i.id}><span className="mono">{itemCode(i)}</span><span className="muted">{i.model}</span></li>
              ))}
            </ul>
          )}
          {data.photos.length > 0 && (
            <>
              <h2 className="pad-h">Fotos sem identificação</h2>
              <p className="pad-h muted small">Se bipar um código não cadastrado, compare com estas fotos e identifique.</p>
              <div className="photo-strip">
                {data.photos.map((p) => (
                  <div key={p.id}>
                    <CapturePhoto id={p.id} className="thumb-lg" />
                    <span className="small muted">{p.typed_code || p.reported_model || dateTime(p.captured_at)}</span>
                  </div>
                ))}
              </div>
            </>
          )}
        </div>
        <div className="card flush">
          <h2 className="pad-h">Recebidos ({received.length})</h2>
          <p className="pad-h muted small">O bipe já confirma com fonte, cabos e estado bom. Ajuste só as exceções.</p>
          {received.length === 0 ? <div className="empty">Nenhum equipamento recebido ainda.</div> : (
            <ul className="desk-list">
              {received.map((i) => (
                <li key={i.id} className="received">
                  <span>
                    <span className="mono">{itemCode(i)}</span> {!i.expected && <Badge kind="warn">fora do lote</Badge>}
                    <div className="muted small">{i.model}</div>
                  </span>
                  <span className="inspection">
                    <label className="check small"><input type="checkbox" checked={i.inspection.fonte !== false} onChange={(e) => inspect(i, { fonte: e.target.checked })} />Fonte</label>
                    <label className="check small"><input type="checkbox" checked={i.inspection.cabos !== false} onChange={(e) => inspect(i, { cabos: e.target.checked })} />Cabos</label>
                    <select className="compact" value={i.inspection.estado ?? 'bom'} onChange={(e) => inspect(i, { estado: e.target.value as Inspection['estado'] })}>
                      <option value="bom">Bom</option>
                      <option value="avariado">Avariado</option>
                      <option value="sucata">Sucata</option>
                    </select>
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>

      {occurrences.length > 0 && (
        <div className="card flush">
          <h2 className="pad-h">Ocorrências</h2>
          <table className="table">
            <tbody>
              {occurrences.map((s) => (
                <tr key={s.id}>
                  <td className="mono">{s.value}</td>
                  <td><Badge kind={s.result === 'FORA_DO_LOTE' ? 'warn' : 'danger'}>{RESULT_LABEL[s.result] ?? s.result}</Badge></td>
                  <td className="muted small">{dateTime(s.created_at)}</td>
                  <td className="num">
                    {s.result === 'FORA_DO_LOTE' && s.item_id && <button className="btn btn-sm" onClick={() => include(s)}>Incluir e receber</button>}
                    {s.result === 'DESCONHECIDO' && data.photos.length > 0 && (
                      <button className="btn btn-sm" onClick={() => setIdentify({ scanId: s.id, value: s.value })}>Identificar pela foto</button>
                    )}
                    {s.item_id && <Link className="btn btn-sm" to={`/estoque/itens/${s.item_id}`}>Ver item</Link>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {identify && (
        <IdentifyByPhoto
          receiptId={r.id}
          scanId={identify.scanId}
          value={identify.value}
          photos={data.photos}
          onClose={() => setIdentify(null)}
          onDone={() => {
            setIdentify(null)
            setLast(null)
            beep('ok')
            load()
          }}
        />
      )}
      {closing && (
        <CloseReceipt
          id={r.id}
          missing={missing.length}
          occurrences={occurrences.length}
          photos={data.photos.length}
          onClose={() => setClosing(false)}
          onDone={() => {
            setClosing(false)
            load()
          }}
        />
      )}
    </>
  )
}

function IdentifyByPhoto({ receiptId, scanId, value, photos, onClose, onDone }: {
  receiptId: number; scanId: number; value: string; photos: Capture[]; onClose: () => void; onDone: () => void
}) {
  const [chosen, setChosen] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <Modal
      wide
      title={`Identificar ${value} pela foto`}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button
            className="btn btn-primary"
            disabled={!chosen || busy}
            onClick={async () => {
              setBusy(true)
              try {
                await api.post(`/estoque/conferencias/${receiptId}/identificar`, { capture_id: chosen, value, scan_id: scanId })
                onDone()
              } catch (e) {
                setError(e instanceof ApiError && e.code === 'confirmar_coleta' ? e.message + ' Peça ao administrador para resolver na revisão.' : errMsg(e))
              } finally {
                setBusy(false)
              }
            }}
          >
            Confirmar e receber
          </button>
        </>
      }
    >
      <Alert>{error}</Alert>
      <p className="muted">Compare a etiqueta do equipamento em mãos com as fotos e escolha a correspondente. O código <strong>{value}</strong> passará a identificar este equipamento.</p>
      <div className="photo-choice">
        {photos.map((p) => (
          <button key={p.id} type="button" className={chosen === p.id ? 'selected' : ''} onClick={() => setChosen(p.id)}>
            <img src={`/api/estoque/capturas/${p.id}/foto`} alt="Foto da etiqueta" />
            <span className="small">{p.typed_code || p.reported_model || dateTime(p.captured_at)}</span>
          </button>
        ))}
      </div>
    </Modal>
  )
}

function CloseReceipt({ id, missing, occurrences, photos, onClose, onDone }: {
  id: number; missing: number; occurrences: number; photos: number; onClose: () => void; onDone: () => void
}) {
  const [reason, setReason] = useState('')
  const [error, setError] = useState('')
  const pending = missing + occurrences + photos > 0
  return (
    <Modal
      title="Encerrar conferência"
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Voltar</button>
          <button
            className="btn btn-primary"
            disabled={pending && !reason.trim()}
            onClick={async () => {
              try {
                await api.post(`/estoque/conferencias/${id}/encerrar`, { reason })
                onDone()
              } catch (e) {
                setError(errMsg(e))
              }
            }}
          >
            Encerrar e gerar comprovante
          </button>
        </>
      }
    >
      <Alert>{error}</Alert>
      {pending ? (
        <>
          <Alert kind="warning">
            Há pendências:
            <ul>
              {missing > 0 && <li>{missing} equipamento(s) previsto(s) não bipado(s) — continuam com o técnico</li>}
              {photos > 0 && <li>{photos} foto(s) sem identificação</li>}
              {occurrences > 0 && <li>{occurrences} ocorrência(s) sem solução</li>}
            </ul>
          </Alert>
          <Field label="Justificativa (obrigatória)">
            <textarea rows={3} value={reason} onChange={(e) => setReason(e.target.value)} autoFocus placeholder="Ex.: técnico vai trazer o restante amanhã" />
          </Field>
        </>
      ) : (
        <>
          <p>Tudo conferido. Deseja encerrar?</p>
          <Field label="Observação (opcional)">
            <textarea rows={2} value={reason} onChange={(e) => setReason(e.target.value)} />
          </Field>
        </>
      )}
    </Modal>
  )
}

function ReceiptSummary({ data }: { data: ReceiptData }) {
  const [copied, setCopied] = useState(false)
  const text = receiptText(data)
  const r = data.receipt
  return (
    <>
      <div className="page-header">
        <div>
          <h1>Comprovante · {r.technician}</h1>
          <p className="muted">Conferência encerrada em {dateTime(r.closed_at!)} por {r.clerk}</p>
        </div>
        <div className="actions">
          <button className="btn" onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true))}>
            <Copy size={15} /> {copied ? 'Copiado' : 'Copiar'}
          </button>
          {r.technician_whatsapp ? (
            <a className="btn btn-primary" href={waLink(r.technician_whatsapp, text)} target="_blank" rel="noreferrer">
              <MessageCircle size={15} /> Enviar ao técnico pelo WhatsApp
            </a>
          ) : (
            <span className="muted small">O técnico não tem WhatsApp cadastrado.</span>
          )}
        </div>
      </div>
      <div className="card narrow-wide">
        <pre className="message-preview">{text}</pre>
      </div>
      {data.items.length === 0 && <Empty>Nenhum equipamento nesta conferência.</Empty>}
      <Link to="/estoque/lotes">← Voltar para os lotes</Link>
    </>
  )
}
