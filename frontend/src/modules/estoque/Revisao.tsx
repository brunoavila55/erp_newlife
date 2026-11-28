import { useCallback, useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Plus, X } from 'lucide-react'
import { api, ApiError, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { dateTime } from '../../util'
import { CAPTURE_LABEL, CapturePhoto, formatMac, type Capture } from './shared'

interface Suggestion {
  kind: 'SERIAL' | 'MAC' | 'MODEL' | 'MANUFACTURER'
  label: string
  raw: string
  value: string
  confidence: number | null
}

type QueueRow = Capture & { suggestions: Suggestion[]; warnings: string[] }

const FILTERS = [
  ['', 'Aguardando'],
  ['pendencias', 'Com pendência'],
  ['identificadas', 'Identificadas'],
  ['descartadas', 'Descartadas'],
] as const

/** Fila de fotos para identificar. */
export default function Revisao() {
  const [filter, setFilter] = useState('')
  const [list, setList] = useState<QueueRow[] | null>(null)
  const [error, setError] = useState('')
  const nav = useNavigate()
  useEffect(() => {
    setList(null)
    api.get<QueueRow[]>('/estoque/revisao?status=' + filter).then(setList).catch((e) => setError(errMsg(e)))
  }, [filter])
  return (
    <>
      <PageHeader title="Revisão de etiquetas" subtitle="Confira a foto, confirme serial e MAC. Só depois disso o equipamento passa a constar com o técnico." />
      <div className="segmented tabs">
        {FILTERS.map(([k, label]) => (
          <button key={k} className={filter === k ? 'on' : ''} onClick={() => setFilter(k)}>{label}</button>
        ))}
      </div>
      <Alert>{error}</Alert>
      {!list ? <Loading /> : list.length === 0 ? <Empty>Nenhuma foto aqui.</Empty> : (
        <div className="review-grid">
          {list.map((c) => {
            const serial = c.suggestions.find((s) => s.kind === 'SERIAL')?.value
            return (
              <button key={c.id} className="review-card" onClick={() => nav(`/estoque/revisao/${c.id}`)}>
                <img src={`/api/estoque/capturas/${c.id}/foto`} alt="" loading="lazy" />
                <div>
                  <strong>{c.technician}</strong>
                  <span className="muted small">{dateTime(c.captured_at)}</span>
                  <span className="mono small">{serial || c.typed_code || c.barcode_code || 'sem leitura'}</span>
                  <Badge kind={CAPTURE_LABEL[c.status][1]}>{c.review_issue && c.status === 'REVISAR' ? 'Pendência' : CAPTURE_LABEL[c.status][0]}</Badge>
                </div>
              </button>
            )
          })}
        </div>
      )}
    </>
  )
}

interface Detail {
  capture: Capture
  ocr: { id: number; ok: boolean; engine: string; raw_text: string; suggestions: Suggestion[]; warnings: string[]; error: string; created_at: string }[]
  item: { id: number; serial: string; holder_label: string } | null
}

export function RevisaoDetalhe() {
  const { id } = useParams()
  const nav = useNavigate()
  const [d, setD] = useState<Detail | null>(null)
  const [error, setError] = useState('')
  const [serial, setSerial] = useState('')
  const [macs, setMacs] = useState<string[]>([''])
  const [model, setModel] = useState('')
  const [manufacturer, setManufacturer] = useState('')
  const [confirmMove, setConfirmMove] = useState<string | null>(null)
  const [notes, setNotes] = useState('')
  const [action, setAction] = useState<'pendencia' | 'descartar' | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(() => {
    api.get<Detail>(`/estoque/revisao/${id}`).then((x) => {
      setD(x)
      const last = x.ocr.find((o) => o.ok)
      const sug = last?.suggestions ?? []
      setSerial(sug.find((s) => s.kind === 'SERIAL')?.value ?? x.capture.typed_code.toUpperCase())
      const ms = sug.filter((s) => s.kind === 'MAC').map((s) => formatMac(s.value))
      setMacs(ms.length ? ms : [x.capture.barcode_code || ''])
      setModel(sug.find((s) => s.kind === 'MODEL')?.value ?? x.capture.reported_model)
      setManufacturer(sug.find((s) => s.kind === 'MANUFACTURER')?.value ?? '')
    }).catch((e) => setError(errMsg(e)))
  }, [id])
  useEffect(load, [load])

  if (!d) return error ? <Alert>{error}</Alert> : <Loading />
  const c = d.capture
  const done = c.status === 'IDENTIFICADA' || c.status === 'DESCARTADA'
  const last = d.ocr[0]

  const next = async () => {
    const queue = await api.get<QueueRow[]>('/estoque/revisao').catch(() => [] as QueueRow[])
    const other = queue.find((q) => q.id !== c.id && !q.review_issue)
    nav(other ? `/estoque/revisao/${other.id}` : '/estoque/revisao')
  }

  const identify = async (confirm = false) => {
    setBusy(true)
    setError('')
    try {
      await api.post(`/estoque/revisao/${c.id}/identificar`, { serial, macs: macs.filter((m) => m.trim()), model, manufacturer, confirm, notes })
      setConfirmMove(null)
      await next()
    } catch (e) {
      if (e instanceof ApiError && e.code === 'confirmar_coleta') setConfirmMove(e.message)
      else setError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }

  const use = (s: Suggestion) => {
    if (s.kind === 'SERIAL') setSerial(s.value)
    if (s.kind === 'MODEL') setModel(s.value)
    if (s.kind === 'MANUFACTURER') setManufacturer(s.value)
    if (s.kind === 'MAC' && !macs.includes(formatMac(s.value))) setMacs([...macs.filter((m) => m.trim()), formatMac(s.value)])
  }

  return (
    <>
      <PageHeader
        title={`Foto de ${c.technician}`}
        subtitle={`${dateTime(c.captured_at)}${c.service_order ? ` · OS ${c.service_order}` : ''}`}
        actions={<Badge kind={CAPTURE_LABEL[c.status][1]}>{CAPTURE_LABEL[c.status][0]}</Badge>}
      />
      <div className="review-layout">
        <div className="card review-photo">
          <CapturePhoto id={c.id} />
          <p className="muted small center">Clique na foto para ampliar.</p>
        </div>
        <div>
          <Alert>{error}</Alert>
          {c.review_issue && <Alert kind="warning">{c.status === 'DESCARTADA' ? 'Descartada: ' : 'Pendência: '}{c.review_issue}</Alert>}
          {d.item && (
            <Alert kind="success">
              Identificada como <Link to={`/estoque/itens/${d.item.id}`}>{d.item.serial || 'equipamento ' + d.item.id}</Link> — {d.item.holder_label}.
            </Alert>
          )}
          <div className="card">
            <h2>O técnico informou</h2>
            <dl className="kv">
              <dt>Código digitado</dt><dd className="mono">{c.typed_code || '—'}</dd>
              <dt>Lido no aparelho</dt><dd className="mono">{c.barcode_code || '—'}</dd>
              <dt>Modelo</dt><dd>{c.reported_model || '—'}</dd>
              <dt>Estado</dt><dd>{c.condition || '—'}</dd>
              <dt>Acompanha</dt><dd>{c.accessories.join(', ') || '—'}</dd>
              {c.tech_notes && <><dt>Observação</dt><dd>{c.tech_notes}</dd></>}
            </dl>
          </div>
          {last && (
            <div className="card">
              <h2>Leitura automática</h2>
              {!last.ok ? (
                <p className="muted">{last.error.includes('indisponível') ? 'OCR não instalado no servidor: identifique pela foto.' : 'A leitura falhou: ' + last.error}</p>
              ) : last.suggestions.length === 0 ? (
                <p className="muted">Nenhum valor reconhecido. Identifique pela foto.</p>
              ) : (
                <div className="suggestions">
                  {last.suggestions.map((s, i) => (
                    <button key={i} type="button" className="suggestion" onClick={() => use(s)} disabled={done} title="Usar este valor">
                      <span className="muted small">{s.label}</span>
                      <span className="mono">{s.kind === 'MAC' ? formatMac(s.value) : s.value}</span>
                      {s.confidence !== null && <span className={'small ' + (s.confidence < 0.8 ? 'warn-text' : 'muted')}>{Math.round(s.confidence * 100)}%</span>}
                    </button>
                  ))}
                </div>
              )}
              {last.ok && last.warnings.length > 0 && <p className="small warn-text">{last.warnings.join(' · ')}</p>}
            </div>
          )}
          {!done && (
            <div className="card">
              <h2>Confirmar identificação</h2>
              <Field label="Serial">
                <input className="mono" value={serial} onChange={(e) => setSerial(e.target.value.toUpperCase())} autoFocus />
              </Field>
              <span className="field-label">MAC</span>
              {macs.map((m, i) => (
                <div key={i} className="input-action mac-row">
                  <input className="mono" value={m} placeholder="AA:BB:CC:DD:EE:FF" onChange={(e) => setMacs(macs.map((x, j) => (j === i ? e.target.value : x)))} />
                  {macs.length > 1 && <button type="button" className="icon-btn" aria-label="Remover MAC" onClick={() => setMacs(macs.filter((_, j) => j !== i))}><X size={15} /></button>}
                </div>
              ))}
              <button type="button" className="link small add-mac" onClick={() => setMacs([...macs, ''])}><Plus size={13} /> outro MAC</button>
              <div className="form-grid">
                <Field label="Modelo"><input value={model} onChange={(e) => setModel(e.target.value)} /></Field>
                <Field label="Fabricante"><input value={manufacturer} onChange={(e) => setManufacturer(e.target.value)} /></Field>
              </div>
              <div className="actions">
                <button className="btn btn-primary" disabled={busy} onClick={() => identify(false)}>Confirmar e ir para a próxima</button>
                <button className="btn" onClick={() => { setNotes(''); setAction('pendencia') }}>Marcar pendência</button>
                <button className="btn btn-danger-ghost" onClick={() => { setNotes(''); setAction('descartar') }}>Descartar</button>
                {(c.status === 'REVISAR' || c.status === 'OCR_FALHOU') && (
                  <button className="btn" onClick={() => api.post(`/estoque/revisao/${c.id}/reprocessar`).then(load).catch((e) => setError(errMsg(e)))}>Ler de novo</button>
                )}
              </div>
            </div>
          )}
          {last?.ok && last.raw_text && (
            <details className="card">
              <summary>Texto bruto lido</summary>
              <pre className="message-preview">{last.raw_text}</pre>
            </details>
          )}
        </div>
      </div>

      {confirmMove && (
        <Modal
          title="Registrar nova coleta?"
          onClose={() => setConfirmMove(null)}
          footer={<><button className="btn" onClick={() => setConfirmMove(null)}>Cancelar</button><button className="btn btn-primary" disabled={!notes.trim() || busy} onClick={() => identify(true)}>Registrar coleta</button></>}
        >
          <Alert kind="warning">{confirmMove}</Alert>
          <Field label="Justificativa">
            <textarea rows={3} value={notes} onChange={(e) => setNotes(e.target.value)} autoFocus placeholder="Ex.: equipamento foi reinstalado em outro cliente e recolhido de novo" />
          </Field>
        </Modal>
      )}
      {action && (
        <Modal
          title={action === 'pendencia' ? 'Marcar pendência' : 'Descartar foto'}
          onClose={() => setAction(null)}
          footer={
            <>
              <button className="btn" onClick={() => setAction(null)}>Cancelar</button>
              <button
                className={action === 'descartar' ? 'btn btn-danger' : 'btn btn-primary'}
                disabled={!notes.trim()}
                onClick={async () => {
                  try {
                    if (action === 'pendencia') await api.post(`/estoque/revisao/${c.id}/pendencia`, { issue: notes })
                    else await api.post(`/estoque/revisao/${c.id}/descartar`, { reason: notes })
                    setAction(null)
                    await next()
                  } catch (e) {
                    setError(errMsg(e))
                    setAction(null)
                  }
                }}
              >
                {action === 'pendencia' ? 'Salvar pendência' : 'Descartar'}
              </button>
            </>
          }
        >
          <p className="muted">
            {action === 'pendencia'
              ? 'A foto continua aguardando, marcada com o motivo. Use para etiqueta ilegível ou divergente.'
              : 'Use para foto repetida ou que não é de equipamento. Ela sai das pendências do técnico.'}
          </p>
          <Field label="Motivo"><textarea rows={3} value={notes} onChange={(e) => setNotes(e.target.value)} autoFocus /></Field>
        </Modal>
      )}
    </>
  )
}
