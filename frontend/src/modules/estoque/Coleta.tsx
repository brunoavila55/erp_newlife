import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Camera, CheckCircle2, CloudOff, Image as ImageIcon, RefreshCw, Trash2 } from 'lucide-react'
import { Alert, Field } from '../../components/ui'
import { useSession } from '../../session'
import { beep } from './shared'
import { InstallHint } from './install'
import { detectBarcode, listQueue, MAX_PENDING, preparePhoto, putQueue, removeQueue, sha256Hex, syncQueue, type QueuedCapture } from './queue'

const CONDITIONS = ['Bom', 'Com marcas de uso', 'Avariado']
const ACCESSORIES = ['Fonte', 'Cabo de rede', 'Antenas', 'Caixa']

interface Draft {
  blob: Blob
  url: string
  typed_code: string
  barcode_code: string
  service_order: string
  reported_model: string
  condition: string
  accessories: string[]
  notes: string
}

/** Tela "Coletar": foto da etiqueta, salva no aparelho e enviada quando houver rede. */
export default function Coleta() {
  const { user } = useSession()
  const [draft, setDraft] = useState<Draft | null>(null)
  const [queue, setQueue] = useState<QueuedCapture[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)
  const [online, setOnline] = useState(navigator.onLine)
  const camera = useRef<HTMLInputElement>(null)
  const gallery = useRef<HTMLInputElement>(null)

  const refresh = useCallback(async () => {
    if (user) setQueue(await listQueue(user.id))
  }, [user])

  const sync = useCallback(async () => {
    if (!user || !navigator.onLine) return
    await syncQueue(user.id, refresh)
    refresh()
  }, [user, refresh])

  useEffect(() => {
    refresh().then(sync)
    const up = () => {
      setOnline(true)
      sync()
    }
    const down = () => setOnline(false)
    const visible = () => document.visibilityState === 'visible' && sync()
    window.addEventListener('online', up)
    window.addEventListener('offline', down)
    document.addEventListener('visibilitychange', visible)
    const t = setInterval(sync, 30000)
    return () => {
      window.removeEventListener('online', up)
      window.removeEventListener('offline', down)
      document.removeEventListener('visibilitychange', visible)
      clearInterval(t)
    }
  }, [refresh, sync])

  if (!user) return null

  const pick = async (file?: File) => {
    if (!file) return
    setError('')
    setSaved(false)
    setBusy(true)
    try {
      const blob = await preparePhoto(file)
      const code = await detectBarcode(blob)
      beep('ok')
      setDraft({
        blob, url: URL.createObjectURL(blob), typed_code: '', barcode_code: code, service_order: '', reported_model: '',
        condition: 'Bom', accessories: ['Fonte'], notes: '',
      })
    } catch (e) {
      setError((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const save = async () => {
    if (!draft) return
    if (queue.length >= MAX_PENDING) {
      setError(`Há ${queue.length} fotos esperando envio. Conecte-se à internet e sincronize antes de tirar mais.`)
      return
    }
    setBusy(true)
    try {
      await putQueue({
        client_id: crypto.randomUUID(), user_id: user.id, blob: draft.blob, sha256: await sha256Hex(draft.blob),
        captured_at: new Date().toISOString(), typed_code: draft.typed_code.trim(), barcode_code: draft.barcode_code,
        service_order: draft.service_order.trim(), reported_model: draft.reported_model.trim(), condition: draft.condition,
        accessories: draft.accessories, notes: draft.notes.trim(), status: 'pendente', error: '', attempts: 0,
      })
      URL.revokeObjectURL(draft.url)
      setDraft(null)
      setSaved(true)
      await refresh()
      sync()
    } catch (e) {
      setError('Não foi possível salvar a foto no aparelho: ' + (e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const pending = queue.filter((q) => q.status !== 'erro')
  const failed = queue.filter((q) => q.status === 'erro')

  return (
    <div className="mobile-page">
      <div className="page-header">
        <div>
          <h1>Coletar</h1>
          <p className="muted">Fotografe a etiqueta de cada equipamento recolhido.</p>
        </div>
      </div>

      <InstallHint />
      {!online && (
        <Alert kind="warning">
          <CloudOff size={15} /> Sem internet. Pode continuar fotografando: as fotos ficam no aparelho e são enviadas quando a conexão voltar.
        </Alert>
      )}
      <Alert>{error}</Alert>
      {saved && !draft && (
        <Alert kind="success">
          <CheckCircle2 size={15} /> Foto salva. {online ? 'Enviando…' : 'Será enviada quando houver internet.'}
        </Alert>
      )}

      <input ref={camera} type="file" accept="image/*" capture="environment" hidden onChange={(e) => { pick(e.target.files?.[0]); e.target.value = '' }} />
      <input ref={gallery} type="file" accept="image/*" hidden onChange={(e) => { pick(e.target.files?.[0]); e.target.value = '' }} />

      {!draft ? (
        <div className="capture-actions">
          <button className="btn btn-primary btn-huge" onClick={() => camera.current?.click()} disabled={busy}>
            <Camera size={28} /> {busy ? 'Preparando…' : 'Fotografar etiqueta'}
          </button>
          <button className="btn" onClick={() => gallery.current?.click()} disabled={busy}>
            <ImageIcon size={16} /> Escolher foto da galeria
          </button>
          <p className="muted small center">Enquadre a etiqueta inteira, sem reflexo. O serial e o MAC precisam estar legíveis.</p>
        </div>
      ) : (
        <div className="card">
          <img src={draft.url} alt="Foto tirada" className="draft-photo" />
          {draft.barcode_code && <Alert kind="info">Código lido na foto: <strong>{draft.barcode_code}</strong></Alert>}
          <Field label="Serial ou MAC (opcional)" hint="Digite se a etiqueta estiver difícil de ler na foto.">
            <input value={draft.typed_code} autoCapitalize="characters" onChange={(e) => setDraft({ ...draft, typed_code: e.target.value })} />
          </Field>
          <div className="form-grid">
            <Field label="Ordem de serviço">
              <input inputMode="numeric" value={draft.service_order} onChange={(e) => setDraft({ ...draft, service_order: e.target.value })} />
            </Field>
            <Field label="Modelo">
              <input value={draft.reported_model} onChange={(e) => setDraft({ ...draft, reported_model: e.target.value })} />
            </Field>
          </div>
          <Field label="Estado">
            <div className="segmented full">
              {CONDITIONS.map((c) => (
                <button key={c} type="button" className={draft.condition === c ? 'on' : ''} onClick={() => setDraft({ ...draft, condition: c })}>{c}</button>
              ))}
            </div>
          </Field>
          <span className="field-label">Acompanha</span>
          <div className="check-grid compact">
            {ACCESSORIES.map((a) => (
              <label key={a} className="check">
                <input
                  type="checkbox"
                  checked={draft.accessories.includes(a)}
                  onChange={(e) => setDraft({ ...draft, accessories: e.target.checked ? [...draft.accessories, a] : draft.accessories.filter((x) => x !== a) })}
                />
                {a}
              </label>
            ))}
          </div>
          <Field label="Observação">
            <input value={draft.notes} onChange={(e) => setDraft({ ...draft, notes: e.target.value })} />
          </Field>
          <div className="actions">
            <button className="btn btn-primary btn-lg" onClick={save} disabled={busy}>Salvar foto</button>
            <button className="btn" onClick={() => { URL.revokeObjectURL(draft.url); setDraft(null) }}>Descartar</button>
          </div>
        </div>
      )}

      <div className="card">
        <div className="card-head">
          <h2>Envios</h2>
          <button className="btn btn-sm" onClick={sync} disabled={!online || pending.length === 0}>
            <RefreshCw size={14} /> Sincronizar agora
          </button>
        </div>
        {queue.length === 0 ? (
          <p className="muted">Todas as fotos foram enviadas. Veja o que está com você em <Link to="/estoque/comigo">Comigo</Link>.</p>
        ) : (
          <>
            {pending.length > 0 && (
              <p>
                <strong>{pending.length}</strong> foto(s) no aparelho aguardando envio. Mantenha o aplicativo aberto até terminar.
              </p>
            )}
            {failed.map((f) => (
              <div key={f.client_id} className="queue-error">
                <span>
                  Foto de {new Date(f.captured_at).toLocaleString('pt-BR')}: {f.error}
                </span>
                <button
                  className="btn btn-sm btn-danger-ghost"
                  onClick={async () => {
                    if (confirm('Apagar esta foto do aparelho? Ela não foi aceita pelo servidor.')) {
                      await removeQueue(f.client_id)
                      refresh()
                    }
                  }}
                >
                  <Trash2 size={14} /> Apagar
                </button>
              </div>
            ))}
          </>
        )}
      </div>
    </div>
  )
}
