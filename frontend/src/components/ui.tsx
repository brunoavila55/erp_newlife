import { useEffect, useState, type ReactNode } from 'react'
import { moneyInput, parseMoney, parsePct, pctInput, STATUS_LABEL } from '../format'

export function Field({ label, hint, children, error }: { label: string; hint?: string; error?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span className="field-label">{label}</span>
      {children}
      {error ? <span className="field-error">{error}</span> : hint ? <span className="field-hint">{hint}</span> : null}
    </label>
  )
}

/** Campo de dinheiro: digita "49,90", entrega centavos. */
export function MoneyInput({ value, onChange, disabled }: { value: number; onChange: (c: number) => void; disabled?: boolean }) {
  const [text, setText] = useState(moneyInput(value))
  const [focused, setFocused] = useState(false)
  useEffect(() => {
    if (!focused) setText(moneyInput(value))
  }, [value, focused])
  const parsed = parseMoney(text)
  return (
    <div className={'money' + (parsed === null ? ' invalid' : '')}>
      <span>R$</span>
      <input
        inputMode="decimal"
        value={text}
        disabled={disabled}
        onFocus={() => setFocused(true)}
        onBlur={() => {
          setFocused(false)
          if (parsed !== null) setText(moneyInput(parsed))
        }}
        onChange={(e) => {
          setText(e.target.value)
          const c = parseMoney(e.target.value)
          if (c !== null) onChange(c)
        }}
      />
    </div>
  )
}

export function PercentInput({ value, onChange, disabled }: { value: number; onChange: (bp: number) => void; disabled?: boolean }) {
  const [text, setText] = useState(pctInput(value))
  const [focused, setFocused] = useState(false)
  useEffect(() => {
    if (!focused) setText(pctInput(value))
  }, [value, focused])
  return (
    <div className={'money' + (parsePct(text) === null ? ' invalid' : '')}>
      <input
        inputMode="decimal"
        value={text}
        disabled={disabled}
        onFocus={() => setFocused(true)}
        onBlur={() => setFocused(false)}
        onChange={(e) => {
          setText(e.target.value)
          const bp = parsePct(e.target.value)
          if (bp !== null) onChange(bp)
        }}
      />
      <span>%</span>
    </div>
  )
}

export type Tone = 'ok' | 'warn' | 'danger' | 'info' | 'muted'

/** Etiqueta de estado. Com `children`, usa o tom informado; senão, o rótulo do status. */
export function Badge({ status, kind, children }: { status?: string; kind?: Tone; children?: ReactNode }) {
  if (children !== undefined) return <span className={`badge tone-${kind ?? 'muted'}`}>{children}</span>
  return <span className={`badge badge-${status}`}>{STATUS_LABEL[status ?? ''] ?? status}</span>
}

export function Modal({ title, onClose, children, footer, wide }: { title: string; onClose: () => void; children: ReactNode; footer?: ReactNode; wide?: boolean }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && onClose()
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onClose])
  return (
    <div className="modal-backdrop" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div className={'modal' + (wide ? ' modal-wide' : '')} role="dialog" aria-label={title}>
        <header>
          <h3>{title}</h3>
          <button className="btn-icon" onClick={onClose} aria-label="Fechar">×</button>
        </header>
        <div className="modal-body">{children}</div>
        {footer && <footer>{footer}</footer>}
      </div>
    </div>
  )
}

export function Alert({ kind = 'error', children }: { kind?: 'error' | 'info' | 'success' | 'warning'; children: ReactNode }) {
  if (!children) return null
  return <div className={`alert alert-${kind}`}>{children}</div>
}

export function Toggle({ checked, onChange, label, disabled }: { checked: boolean; onChange: (v: boolean) => void; label: ReactNode; disabled?: boolean }) {
  return (
    <label className={'toggle' + (disabled ? ' disabled' : '')}>
      <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      <span className="toggle-track" aria-hidden />
      <span>{label}</span>
    </label>
  )
}

export function PageHeader({ title, subtitle, actions }: { title: string; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="page-header">
      <div>
        <h1>{title}</h1>
        {subtitle && <p className="muted">{subtitle}</p>}
      </div>
      {actions && <div className="actions">{actions}</div>}
    </div>
  )
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>
}

export function Loading() {
  return <div className="loading">Carregando…</div>
}
