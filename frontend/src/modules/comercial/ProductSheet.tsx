import { useState } from 'react'
import { brl } from '../../format'
import type { Cost, CustomerType, PhoneLine, Prices, Product, Selection } from '../../types'

/**
 * Lista de produtos no formato da planilha de orçamento: cada linha tem a
 * marcação (X), a quantidade, o valor unitário e o total; o gerente também vê
 * o custo. Marcar já coloca a quantidade mínima, e zerar a quantidade desmarca.
 */

type Change = Partial<Selection>

const unitOf = (p: Prices, ct: CustomerType) => (ct === 'pj' ? { m: p.pj_monthly, o: p.pj_once } : { m: p.pf_monthly, o: p.pf_once })

/** Quantidade marcada de um produto de linha/quantidade/sim-não. */
function qtyOf(p: Product, s: Selection) {
  if (p.kind === 'line') return s.line_ids.length
  if (p.kind === 'boolean') return s.checked ? 1 : 0
  return s.qty
}

/** O produto (ou alguma opção dele) está marcado? */
export function isMarked(p: Product, s: Selection) {
  if (p.kind === 'single' || p.kind === 'multi') return s.option_ids.length > 0
  if (p.kind === 'boolean') return s.checked
  return s.checked || qtyOf(p, s) > 0
}

function Money({ m, o, unit }: { m: number; o: number; unit?: boolean }) {
  return (
    <>
      {(m > 0 || o === 0) && <div>{brl(m)}{unit ? '' : <span className="muted small">/mês</span>}</div>}
      {o > 0 && <div className={m > 0 ? 'muted small' : ''}>{m > 0 ? '+ ' : ''}{brl(o)} <span className="muted small">único</span></div>}
    </>
  )
}

function CostCell({ unit, qty, marked }: { unit: Cost; qty: number; marked: boolean }) {
  if (unit.monthly === 0 && unit.once === 0) return <span className="muted small">—</span>
  return (
    <>
      {marked && qty > 0 && <Money m={unit.monthly * qty} o={unit.once * qty} />}
      <div className="muted small">un. {[unit.monthly > 0 && brl(unit.monthly), unit.once > 0 && `${brl(unit.once)} único`].filter(Boolean).join(' + ')}</div>
    </>
  )
}

/** O "−" abaixo do mínimo desmarca; digitar nunca desmarca (dá para apagar e redigitar). */
function Stepper({ value, min, max, onChange, onClear }: { value: number; min: number; max: number; onChange: (n: number) => void; onClear: () => void }) {
  return (
    <div className="stepper sm">
      <button type="button" onClick={() => (value - 1 < min ? onClear() : onChange(value - 1))} aria-label="Diminuir">−</button>
      <input
        inputMode="numeric"
        aria-label="Quantidade"
        value={value}
        onFocus={(e) => e.target.select()}
        onChange={(e) => onChange(Math.max(0, Number(e.target.value.replace(/\D/g, '')) || 0))}
      />
      <button type="button" disabled={max > 0 && value >= max} onClick={() => onChange(Math.max(min, value + 1))} aria-label="Aumentar">+</button>
    </div>
  )
}

export default function ProductSheet({
  products,
  customerType,
  selections,
  onChange,
  lines,
  issuesFor,
  showCost,
}: {
  products: Product[]
  customerType: CustomerType
  selections: Record<number, Selection>
  onChange: (productId: number, c: Change) => void
  lines: PhoneLine[]
  issuesFor: (productId: number) => string[]
  showCost: boolean
}) {
  const [onlyMarked, setOnlyMarked] = useState(false)
  const sel = (id: number): Selection => selections[id] ?? { product_id: id, qty: 0, option_ids: [], line_ids: [], checked: false }

  const markedCount = products.reduce((n, p) => {
    const s = sel(p.id)
    if (p.kind === 'single' || p.kind === 'multi') return n + s.option_ids.length
    return n + (isMarked(p, s) ? 1 : 0)
  }, 0)

  const clearAll = () => {
    for (const p of products) if (isMarked(p, sel(p.id))) onChange(p.id, { qty: 0, checked: false, option_ids: [], line_ids: [] })
  }

  const visible = onlyMarked ? products.filter((p) => isMarked(p, sel(p.id))) : products

  return (
    <div className={'sheet' + (showCost ? ' with-cost' : '')}>
      <div className="sheet-toolbar">
        <span className="muted small">
          {markedCount === 0 ? 'Marque os itens do orçamento.' : `${markedCount} ${markedCount === 1 ? 'item marcado' : 'itens marcados'}`}
        </span>
        <div className="sheet-actions">
          <div className="segmented small" role="radiogroup" aria-label="Exibir">
            <button type="button" role="radio" aria-checked={!onlyMarked} className={!onlyMarked ? 'on' : ''} onClick={() => setOnlyMarked(false)}>Todos</button>
            <button type="button" role="radio" aria-checked={onlyMarked} className={onlyMarked ? 'on' : ''} onClick={() => setOnlyMarked(true)}>Marcados</button>
          </div>
          {markedCount > 0 && <button type="button" className="btn btn-sm" onClick={clearAll}>Desmarcar tudo</button>}
        </div>
      </div>

      <div className="sheet-head" aria-hidden="true">
        <span>Produto</span>
        <span>Quantidade</span>
        <span className="num">Valor unitário</span>
        <span className="num">Total</span>
        {showCost && <span className="num">Custo</span>}
      </div>

      {visible.length === 0 && <div className="sheet-empty muted">Nenhum item marcado. Volte para "Todos" e marque os itens.</div>}

      {visible.map((p) => {
        const s = sel(p.id)
        const issues = issuesFor(p.id)
        if (p.kind === 'single' || p.kind === 'multi') {
          return <OptionGroup key={p.id} product={p} selection={s} customerType={customerType} onChange={(c) => onChange(p.id, c)} issues={issues} showCost={showCost} onlyMarked={onlyMarked} />
        }
        return (
          <ProductRow
            key={p.id}
            product={p}
            selection={s}
            customerType={customerType}
            onChange={(c) => onChange(p.id, c)}
            issues={issues}
            showCost={showCost}
            lines={lines}
          />
        )
      })}
    </div>
  )
}

function ProductRow({
  product: p,
  selection: s,
  customerType,
  onChange,
  issues,
  showCost,
  lines,
}: {
  product: Product
  selection: Selection
  customerType: CustomerType
  onChange: (c: Change) => void
  issues: string[]
  showCost: boolean
  lines: PhoneLine[]
}) {
  const marked = isMarked(p, s)
  const qty = qtyOf(p, s)
  const unit = unitOf(p.prices, customerType)
  const billable = Math.max(0, qty - p.included_qty)
  const minQty = Math.max(1, p.min_qty)

  const toggle = (on: boolean) => {
    if (p.kind === 'boolean') onChange({ checked: on })
    else if (p.kind === 'line') onChange(on ? { checked: true } : { checked: false, line_ids: [] })
    else onChange(on ? { checked: true, qty: Math.max(minQty, s.qty) } : { checked: false, qty: 0 })
  }

  const hints = [
    p.included_qty > 0 && `${p.included_qty} incluso(s) sem custo`,
    p.max_qty > 0 && `máx. ${p.max_qty}`,
    p.min_qty > 1 && `mín. ${p.min_qty}`,
  ].filter(Boolean).join(' · ')

  return (
    <div className={'sheet-row' + (marked ? ' on' : '') + (issues.length ? ' has-issue' : '')}>
      <label className="sheet-name">
        <input type="checkbox" checked={marked} onChange={(e) => toggle(e.target.checked)} />
        <span>
          <strong>{p.name}{p.required && <span className="req"> *</span>}</strong>
          {p.description && <span className="muted small block">{p.description}</span>}
          {hints && <span className="muted small block">{hints}</span>}
        </span>
      </label>
      <div className="sheet-qty">
        {!marked ? (
          <span className="muted">—</span>
        ) : p.kind === 'quantity' ? (
          <Stepper value={s.qty} min={minQty} max={p.max_qty} onChange={(n) => onChange({ qty: n })} onClear={() => toggle(false)} />
        ) : p.kind === 'line' ? (
          <span>{qty} {qty === 1 ? 'linha' : 'linhas'}</span>
        ) : (
          <span>1</span>
        )}
      </div>
      <div className="sheet-unit num" data-label="Valor unitário"><Money m={unit.m} o={unit.o} unit /></div>
      <div className="sheet-total num" data-label="Total">
        {marked && qty > 0 ? <strong><Money m={unit.m * billable} o={unit.o * billable} /></strong> : <span className="muted">—</span>}
      </div>
      {showCost && <div className="sheet-cost num" data-label="Custo"><CostCell unit={p.costs} qty={qty} marked={marked} /></div>}
      {p.kind === 'line' && marked && (
        <div className="sheet-extra">
          <LinePicker lines={lines} selected={s.line_ids} onChange={(ids) => onChange({ line_ids: ids, checked: true })} max={p.max_qty} />
        </div>
      )}
      {issues.length > 0 && <div className="sheet-extra">{issues.map((i) => <div key={i} className="field-error">{i}</div>)}</div>}
    </div>
  )
}

function OptionGroup({
  product: p,
  selection: s,
  customerType,
  onChange,
  issues,
  showCost,
  onlyMarked,
}: {
  product: Product
  selection: Selection
  customerType: CustomerType
  onChange: (c: Change) => void
  issues: string[]
  showCost: boolean
  onlyMarked: boolean
}) {
  const single = p.kind === 'single'
  const options = p.options.filter((o) => o.active && (!onlyMarked || s.option_ids.includes(o.id)))
  const pick = (id: number) => {
    const on = s.option_ids.includes(id)
    if (single) onChange({ option_ids: on && !p.required ? [] : [id] })
    else onChange({ option_ids: on ? s.option_ids.filter((x) => x !== id) : [...s.option_ids, id] })
  }
  return (
    <div className={'sheet-group' + (issues.length ? ' has-issue' : '')}>
      <div className="sheet-group-head">
        <strong>{p.name}{p.required && <span className="req"> *</span>}</strong>
        <span className="muted small">{single ? (p.required ? 'escolha uma opção' : 'escolha uma opção, se houver') : 'marque quantas quiser'}</span>
        {p.description && <span className="muted small block">{p.description}</span>}
      </div>
      {options.map((o) => {
        const on = s.option_ids.includes(o.id)
        const unit = unitOf(o.prices, customerType)
        return (
          <div key={o.id} className={'sheet-row option-row-item' + (on ? ' on' : '')}>
            <label className="sheet-name">
              {/* Rádio que desmarca no 2º clique quando a escolha é opcional. */}
              <input type={single ? 'radio' : 'checkbox'} name={`p${p.id}`} checked={on} onChange={() => {}} onClick={() => pick(o.id)} />
              <span><strong>{o.name}</strong></span>
            </label>
            <div className="sheet-qty">{on ? <span>1</span> : <span className="muted">—</span>}</div>
            <div className="sheet-unit num" data-label="Valor unitário"><Money m={unit.m} o={unit.o} unit /></div>
            <div className="sheet-total num" data-label="Total">{on ? <strong><Money m={unit.m} o={unit.o} /></strong> : <span className="muted">—</span>}</div>
            {showCost && <div className="sheet-cost num" data-label="Custo"><CostCell unit={o.costs} qty={1} marked={on} /></div>}
          </div>
        )
      })}
      {issues.length > 0 && <div className="sheet-extra pad-x">{issues.map((i) => <div key={i} className="field-error">{i}</div>)}</div>}
    </div>
  )
}

function LinePicker({ lines, selected, onChange, max }: { lines: PhoneLine[]; selected: number[]; onChange: (ids: number[]) => void; max: number }) {
  const [q, setQ] = useState('')
  const byId = new Map(lines.map((l) => [l.id, l]))
  const needle = q.trim().toLowerCase()
  const available = lines.filter((l) => !selected.includes(l.id) && (!needle || l.number.toLowerCase().includes(needle) || l.area.toLowerCase().includes(needle)))
  const full = max > 0 && selected.length >= max
  return (
    <div className="line-picker">
      <div className="chips">
        {selected.length === 0 && <span className="muted small">Escolha os números abaixo.</span>}
        {selected.map((id) => (
          <span key={id} className="chip">
            {byId.get(id)?.number ?? `#${id}`}
            <button type="button" onClick={() => onChange(selected.filter((x) => x !== id))} aria-label="Remover">×</button>
          </span>
        ))}
      </div>
      <input placeholder="Buscar número ou região…" value={q} onChange={(e) => setQ(e.target.value)} />
      <div className="line-list">
        {available.length === 0 && <div className="muted small pad">Nenhuma linha disponível{needle ? ' para essa busca' : '. Peça ao admin para cadastrar linhas'}.</div>}
        {available.slice(0, 60).map((l) => (
          <button key={l.id} type="button" disabled={full} onClick={() => onChange([...selected, l.id])}>
            <span>{l.number}</span>
            <span className="muted small">{l.area}</span>
          </button>
        ))}
      </div>
    </div>
  )
}
