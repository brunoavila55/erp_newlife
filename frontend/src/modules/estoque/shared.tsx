import { useEffect, useRef, useState, type ReactNode } from 'react'
import { api, errMsg } from '../../api'
import type { Tone } from '../../components/ui'

// ---------- tipos ----------

export interface Holder {
  city_id: number | null
  technician_id: number | null
  shipment_id: number | null
}

export interface Item {
  id: number
  kind: 'roteador' | 'chip'
  serial: string
  mac: string
  iccid: string
  model: string
  manufacturer: string
  carrier: string
  mvno_display: string
  operator_status: string
  subscriber: string
  holder: Holder
  holder_label: string
  holder_since: string
}

export interface Capture {
  id: number
  client_id: string
  technician_id: number
  technician: string
  status: 'OCR_PENDENTE' | 'OCR_PROCESSANDO' | 'REVISAR' | 'OCR_FALHOU' | 'IDENTIFICADA' | 'DESCARTADA'
  captured_at: string
  received_at: string
  typed_code: string
  barcode_code: string
  service_order: string
  reported_model: string
  condition: string
  accessories: string[]
  tech_notes: string
  item_id: number | null
  review_issue: string
  reviewed_at: string | null
}

export interface Tech {
  id: number
  name: string
  whatsapp: string
  active: boolean
  routers: number
  sims: number
  photos: number
  open_batches: number
  oldest_since: string | null
}

/** Código principal de um item, para exibir. */
export const itemCode = (it: Pick<Item, 'kind' | 'serial' | 'mac' | 'iccid'>) =>
  it.kind === 'chip' ? it.iccid : it.serial || formatMac(it.mac) || '—'

export const formatMac = (m: string) => (m.length === 12 ? m.match(/.{2}/g)!.join(':') : m)

export const pad4 = (n: number) => String(n).padStart(4, '0')

export const CAPTURE_LABEL: Record<Capture['status'], [string, Tone]> = {
  OCR_PENDENTE: ['Lendo etiqueta', 'info'],
  OCR_PROCESSANDO: ['Lendo etiqueta', 'info'],
  REVISAR: ['Aguardando revisão', 'warn'],
  OCR_FALHOU: ['Leitura falhou', 'danger'],
  IDENTIFICADA: ['Identificada', 'ok'],
  DESCARTADA: ['Descartada', 'muted'],
}

// ---------- som ----------

let audio: AudioContext | undefined
type Sound = 'ok' | 'warn' | 'error'

/** Bipe curto: agudo para sucesso, duplo para aviso, grave para erro. */
export function beep(kind: Sound) {
  try {
    audio ??= new AudioContext()
    if (audio.state === 'suspended') void audio.resume()
    const now = audio.currentTime
    const tones: [number, number, OscillatorType][] =
      kind === 'ok' ? [[1046, 0.12, 'sine']] : kind === 'warn' ? [[660, 0.09, 'triangle'], [660, 0.09, 'triangle']] : [[220, 0.32, 'square']]
    let t = now
    for (const [freq, dur, type] of tones) {
      const osc = audio.createOscillator()
      const gain = audio.createGain()
      osc.type = type
      osc.frequency.value = freq
      gain.gain.setValueAtTime(0.12, t)
      gain.gain.exponentialRampToValueAtTime(0.001, t + dur)
      osc.connect(gain).connect(audio.destination)
      osc.start(t)
      osc.stop(t + dur)
      t += dur + 0.05
    }
    if (kind === 'error') navigator.vibrate?.(200)
  } catch {
    /* sem áudio */
  }
}

// ---------- campo de bipe ----------

/**
 * Campo para leitor de código de barras em modo teclado. Envia no Enter (ou
 * Tab) e volta o foco sozinho, para o bipe nunca cair em outro lugar.
 */
export function ScanInput({
  onScan,
  placeholder = 'Bipe ou digite o código',
  disabled,
  keepFocus = true,
  label,
}: {
  onScan: (code: string) => void | Promise<void>
  placeholder?: string
  disabled?: boolean
  keepFocus?: boolean
  label?: ReactNode
}) {
  const ref = useRef<HTMLInputElement>(null)
  const [value, setValue] = useState('')
  const [busy, setBusy] = useState(false)
  useEffect(() => {
    if (!keepFocus) return
    ref.current?.focus()
    const t = setInterval(() => {
      const active = document.activeElement
      const typing = active && active !== ref.current && ['INPUT', 'TEXTAREA', 'SELECT'].includes(active.tagName)
      if (!typing && !document.querySelector('.modal-backdrop')) ref.current?.focus()
    }, 800)
    return () => clearInterval(t)
  }, [keepFocus])
  const submit = async () => {
    const code = value.trim()
    if (!code || busy) return
    setBusy(true)
    setValue('')
    try {
      await onScan(code)
    } finally {
      setBusy(false)
      ref.current?.focus()
    }
  }
  return (
    <label className="scan-input">
      {label && <span className="field-label">{label}</span>}
      <input
        ref={ref}
        value={value}
        disabled={disabled}
        placeholder={placeholder}
        autoComplete="off"
        autoCapitalize="none"
        spellCheck={false}
        onChange={(e) => setValue(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === 'Tab') {
            if (value.trim()) {
              e.preventDefault()
              submit()
            }
          }
        }}
      />
    </label>
  )
}

// ---------- foto protegida ----------

export function CapturePhoto({ id, className, alt = 'Foto da etiqueta' }: { id: number; className?: string; alt?: string }) {
  const [zoom, setZoom] = useState(false)
  const src = `/api/estoque/capturas/${id}/foto`
  return (
    <>
      <img src={src} alt={alt} loading="lazy" className={'capture-photo ' + (className ?? '')} onClick={() => setZoom(true)} />
      {zoom && (
        <div className="lightbox" onClick={() => setZoom(false)} role="dialog" aria-label="Foto ampliada">
          <img src={src} alt={alt} />
          <span className="muted small">Toque para fechar</span>
        </div>
      )}
    </>
  )
}

// ---------- técnicos da cidade ----------

export function useTechnicians(dep?: unknown) {
  const [list, setList] = useState<Tech[]>([])
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<Tech[]>('/estoque/tecnicos').then(setList).catch((e) => setError(errMsg(e)))
  }, [dep])
  return { technicians: list, error }
}

export const newKey = () => crypto.randomUUID()
