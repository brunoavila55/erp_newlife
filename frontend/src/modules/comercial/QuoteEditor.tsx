import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { api, ApiError, errMsg } from '../../api'
import { useComercial } from './context'
import CustomerInput from './CustomerInput'
import QuoteTotals from './QuoteTotals'
import { Alert, Empty, Field, Loading, PageHeader, PercentInput } from '../../components/ui'
import { brl, pct } from '../../format'
import type { Calc, CustomerField, CustomerType, PhoneLine, Product, QuoteDetail, SaleType, Selection } from '../../types'

const emptySel = (productId: number): Selection => ({ product_id: productId, qty: 0, option_ids: [], line_ids: [], checked: false })

function priceText(p: { pf_monthly: number; pj_monthly: number; pf_once: number; pj_once: number }, ct: CustomerType, unit = '') {
  const m = ct === 'pj' ? p.pj_monthly : p.pf_monthly
  const o = ct === 'pj' ? p.pj_once : p.pf_once
  const parts = []
  if (m > 0 || o === 0) parts.push(`${brl(m)}/mês${unit}`)
  if (o > 0) parts.push(`${brl(o)} único${unit}`)
  return parts.join(' + ')
}

export default function QuoteEditor() {
  const { id } = useParams()
  const quoteId = id ? Number(id) : 0
  const nav = useNavigate()
  const { settings, maxDiscount } = useComercial()

  const [saleTypes, setSaleTypes] = useState<SaleType[] | null>(null)
  const [fields, setFields] = useState<CustomerField[]>([])
  const [lines, setLines] = useState<PhoneLine[]>([])
  const [loadError, setLoadError] = useState('')

  const [saleTypeId, setSaleTypeId] = useState(0)
  const [customerType, setCustomerType] = useState<CustomerType>('pf')
  const [selections, setSelections] = useState<Record<number, Selection>>({})
  const [customerData, setCustomerData] = useState<Record<string, string>>({})
  const [discountBp, setDiscountBp] = useState(0)
  const [activationDate, setActivationDate] = useState('')
  const [dueDay, setDueDay] = useState(0)
  const [notes, setNotes] = useState('')
  const [originalStatus, setOriginalStatus] = useState('rascunho')
  const [code, setCode] = useState('')

  const [calc, setCalc] = useState<Calc | null>(null)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const [issues, setIssues] = useState<string[]>([])
  const [attempted, setAttempted] = useState(false)

  useEffect(() => {
    const load = async () => {
      const [types, flds] = await Promise.all([api.get<SaleType[]>('/comercial/sale-types'), api.get<CustomerField[]>('/comercial/customer-fields')])
      setFields(flds)
      if (quoteId) {
        const q = await api.get<QuoteDetail>(`/comercial/quotes/${quoteId}`)
        if (!q.can_edit) {
          nav(`/comercial/orcamentos/${quoteId}`, { replace: true })
          return
        }
        // Tipo de venda desativado depois do orçamento: busca mesmo assim.
        if (!types.some((t) => t.id === q.sale_type_id)) {
          try {
            types.push(await api.get<SaleType>(`/comercial/sale-types/${q.sale_type_id}`))
          } catch {
            /* sem acesso */
          }
        }
        setSaleTypeId(q.sale_type_id)
        setCustomerType(q.customer_type)
        setSelections(Object.fromEntries(q.selections.map((s) => [s.product_id, { ...emptySel(s.product_id), ...s }])))
        setCustomerData(q.customer_data)
        setDiscountBp(q.discount_bp)
        setActivationDate(q.activation_date ?? '')
        setDueDay(q.due_day ?? 0)
        setNotes(q.notes)
        setOriginalStatus(q.status)
        setCode(q.code)
      } else if (types.length === 1) {
        setSaleTypeId(types[0].id)
      }
      setSaleTypes(types)
    }
    load().catch((e) => setLoadError(errMsg(e)))
  }, [quoteId, nav])

  const saleType = saleTypes?.find((t) => t.id === saleTypeId)
  const products = useMemo(
    () => (saleType?.products ?? []).filter((p) => p.active && (p.customer_type === 'ambos' || p.customer_type === customerType)),
    [saleType, customerType],
  )
  const hasLines = products.some((p) => p.kind === 'line')

  const loadLines = () =>
    api.get<PhoneLine[]>(`/comercial/lines?picker=1${quoteId ? `&for_quote=${quoteId}` : ''}`).then(setLines).catch(() => setLines([]))
  useEffect(() => {
    if (hasLines) loadLines()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [hasLines, quoteId])

  const payload = useMemo(
    () => ({
      sale_type_id: saleTypeId,
      customer_type: customerType,
      customer_data: customerData,
      selections: Object.values(selections),
      discount_bp: discountBp,
      activation_date: activationDate,
      due_day: dueDay,
      notes,
    }),
    [saleTypeId, customerType, customerData, selections, discountBp, activationDate, dueDay, notes],
  )

  // Prévia ao vivo, com debounce; ignora respostas antigas.
  const seq = useRef(0)
  const { customer_data: _cd, notes: _n, ...calcInput } = payload
  const calcKey = JSON.stringify(calcInput)
  useEffect(() => {
    if (!saleTypeId) {
      setCalc(null)
      return
    }
    const mine = ++seq.current
    const t = setTimeout(() => {
      api
        .post<Calc>('/quotes/preview', { ...JSON.parse(calcKey), quote_id: quoteId })
        .then((c) => mine === seq.current && setCalc(c))
        .catch(() => {})
    }, 250)
    return () => clearTimeout(t)
  }, [calcKey, saleTypeId, quoteId])

  const update = (productId: number, change: Partial<Selection>) =>
    setSelections((s) => ({ ...s, [productId]: { ...(s[productId] ?? emptySel(productId)), ...change } }))

  const visibleFields = fields.filter((f) => f.customer_type === customerType)
  const max = maxDiscount
  const issuesFor = (pid: number) => (attempted ? calc?.issues.filter((i) => i.product_id === pid) ?? [] : [])

  const save = async (send: boolean) => {
    setSaving(true)
    setAttempted(true)
    setError('')
    setIssues([])
    try {
      const q = quoteId ? await api.put<QuoteDetail>(`/comercial/quotes/${quoteId}`, payload) : await api.post<QuoteDetail>('/comercial/quotes', payload)
      let flash = 'Orçamento salvo.'
      if (send && q.status === 'rascunho') {
        try {
          await api.post(`/comercial/quotes/${q.id}/status`, { status: 'enviado' })
          flash = 'Orçamento salvo e marcado como enviado.'
        } catch (e) {
          const extra = e instanceof ApiError && e.issues.length ? ' ' + e.issues.join(' ') : ''
          flash = `Orçamento salvo como rascunho, mas não pôde ser enviado: ${errMsg(e)}${extra}`
        }
      }
      nav(`/comercial/orcamentos/${q.id}`, { state: { flash } })
    } catch (e) {
      setError(errMsg(e))
      if (e instanceof ApiError) {
        setIssues(e.issues)
        if (e.code === 'linha_indisponivel') loadLines()
      }
    } finally {
      setSaving(false)
    }
  }

  if (loadError) return <Alert>{loadError}</Alert>
  if (!saleTypes) return <Loading />

  return (
    <>
      <PageHeader
        title={quoteId ? `Editar ${code}` : 'Novo orçamento'}
        subtitle={quoteId && originalStatus === 'enviado' ? 'Este orçamento já foi enviado: os dados obrigatórios do cliente precisam estar completos.' : undefined}
      />
      {saleTypes.length === 0 && <Empty>Nenhum tipo de venda ativo. Peça ao admin para cadastrar.</Empty>}

      <div className="editor">
        <div className="editor-main">
          <section className="card">
            <h2><span className="step">1</span> Tipo de venda e cliente</h2>
            <div className="choice-grid">
              {saleTypes.map((t) => (
                <button
                  key={t.id}
                  type="button"
                  className={'choice' + (t.id === saleTypeId ? ' selected' : '')}
                  onClick={() => {
                    if (t.id !== saleTypeId) {
                      setSaleTypeId(t.id)
                      setSelections({})
                    }
                  }}
                >
                  <strong>{t.name}</strong>
                  {t.description && <span className="muted small">{t.description}</span>}
                </button>
              ))}
            </div>
            <div className="segmented" role="radiogroup" aria-label="Tipo de cliente">
              {(['pf', 'pj'] as const).map((ct) => (
                <button key={ct} type="button" role="radio" aria-checked={customerType === ct} className={customerType === ct ? 'on' : ''} onClick={() => setCustomerType(ct)}>
                  {ct === 'pf' ? 'Pessoa física (PF)' : 'Pessoa jurídica (PJ)'}
                </button>
              ))}
            </div>
          </section>

          {saleType && (
            <section className="card">
              <h2><span className="step">2</span> Produtos</h2>
              {products.length === 0 && <Empty>Nenhum produto disponível para {customerType.toUpperCase()}.</Empty>}
              <div className="products">
                {products.map((p) => (
                  <ProductInput
                    key={p.id}
                    product={p}
                    customerType={customerType}
                    selection={selections[p.id] ?? emptySel(p.id)}
                    onChange={(c) => update(p.id, c)}
                    lines={lines}
                    issues={issuesFor(p.id).map((i) => i.message)}
                  />
                ))}
              </div>
            </section>
          )}

          {saleType && (
            <section className="card">
              <h2><span className="step">3</span> Dados do cliente</h2>
              <p className="muted small">Campos com * são obrigatórios para enviar ou aprovar. Você pode salvar o rascunho incompleto.</p>
              <div className="form-grid">
                {visibleFields.map((f) => (
                  <div key={f.id} className={f.field_type === 'textarea' ? 'span-2' : ''}>
                    <Field label={f.label + (f.required ? ' *' : '')}>
                      <CustomerInput field={f} value={customerData[f.field_key] ?? ''} onChange={(v) => setCustomerData((d) => ({ ...d, [f.field_key]: v }))} />
                    </Field>
                  </div>
                ))}
              </div>
            </section>
          )}

          {saleType && (
            <section className="card">
              <h2><span className="step">4</span> Condições</h2>
              <div className="form-grid">
                <Field label="Data de ativação prevista" hint="Usada no cálculo do pró-rata">
                  <input type="date" value={activationDate} onChange={(e) => setActivationDate(e.target.value)} />
                </Field>
                <Field label="Dia de vencimento">
                  <select value={dueDay} onChange={(e) => setDueDay(Number(e.target.value))}>
                    <option value={0}>Selecione…</option>
                    {(settings?.due_days.length ? settings.due_days : Array.from({ length: 28 }, (_, i) => i + 1)).map((d) => (
                      <option key={d} value={d}>Dia {d}</option>
                    ))}
                  </select>
                </Field>
                {(max > 0 || discountBp > 0) && (
                  <Field label="Desconto na mensalidade" hint={max > 0 ? `Seu limite: ${pct(max)}` : 'Desconto definido por outro usuário'}>
                    <PercentInput value={discountBp} onChange={setDiscountBp} disabled={max === 0} />
                  </Field>
                )}
                <div className="span-2">
                  <Field label="Observações (aparecem na proposta)">
                    <textarea rows={3} value={notes} onChange={(e) => setNotes(e.target.value)} />
                  </Field>
                </div>
              </div>
            </section>
          )}
        </div>

        <aside className="editor-side">
          <div className="card sticky">
            <h2>Resumo</h2>
            {!calc && <p className="muted">Escolha o tipo de venda.</p>}
            {calc && <QuoteTotals calc={calc} />}
            {calc && calc.issues.length > 0 && (
              <ul className="issues" aria-label="Pendências">
                {calc.issues.map((i, k) => <li key={k}>{i.message}</li>)}
              </ul>
            )}
            {error && (
              <Alert>
                {error}
                {issues.length > 1 && <ul>{issues.slice(1).map((i) => <li key={i}>{i}</li>)}</ul>}
              </Alert>
            )}
            <div className="stack">
              <button className="btn btn-primary btn-block" disabled={saving || !saleTypeId} onClick={() => save(originalStatus === 'rascunho')}>
                {originalStatus === 'rascunho' ? 'Salvar e marcar como enviado' : 'Salvar alterações'}
              </button>
              {originalStatus === 'rascunho' && (
                <button className="btn btn-block" disabled={saving || !saleTypeId} onClick={() => save(false)}>Salvar rascunho</button>
              )}
            </div>
          </div>
        </aside>
      </div>
    </>
  )
}

function ProductInput({
  product: p,
  customerType,
  selection,
  onChange,
  lines,
  issues,
}: {
  product: Product
  customerType: CustomerType
  selection: Selection
  onChange: (c: Partial<Selection>) => void
  lines: PhoneLine[]
  issues: string[]
}) {
  const limits = [
    p.min_qty > 0 || p.required ? `mín. ${Math.max(p.min_qty, p.required ? 1 : 0)}` : '',
    p.max_qty > 0 ? `máx. ${p.max_qty}` : '',
    p.included_qty > 0 ? `${p.included_qty} incluso(s)` : '',
  ].filter(Boolean).join(' · ')

  return (
    <div className={'product' + (issues.length ? ' has-issue' : '')}>
      <div className="product-head">
        <div>
          <strong>{p.name}{p.required && <span className="req"> *</span>}</strong>
          {p.description && <div className="muted small">{p.description}</div>}
        </div>
        {(p.kind === 'line' || p.kind === 'quantity' || p.kind === 'boolean') && (
          <div className="price-tag">{priceText(p.prices, customerType, p.kind === 'boolean' ? '' : ' cada')}</div>
        )}
      </div>

      {p.kind === 'quantity' && (
        <div className="stepper-row">
          <div className="stepper">
            <button type="button" onClick={() => onChange({ qty: Math.max(0, selection.qty - 1) })} aria-label="Diminuir">−</button>
            <input
              inputMode="numeric"
              value={selection.qty}
              onChange={(e) => onChange({ qty: Math.max(0, Number(e.target.value.replace(/\D/g, '')) || 0) })}
            />
            <button type="button" onClick={() => onChange({ qty: selection.qty + 1 })} aria-label="Aumentar">+</button>
          </div>
          {limits && <span className="muted small">{limits}</span>}
        </div>
      )}

      {p.kind === 'boolean' && (
        <label className="check">
          <input type="checkbox" checked={selection.checked} onChange={(e) => onChange({ checked: e.target.checked })} />
          Incluir
        </label>
      )}

      {(p.kind === 'single' || p.kind === 'multi') && (
        <div className="options">
          {p.options.filter((o) => o.active).map((o) => {
            const on = selection.option_ids.includes(o.id)
            return (
              <label key={o.id} className={'option' + (on ? ' selected' : '')}>
                <input
                  type={p.kind === 'single' ? 'radio' : 'checkbox'}
                  name={`p${p.id}`}
                  checked={on}
                  onChange={() => {
                    if (p.kind === 'single') onChange({ option_ids: on && !p.required ? [] : [o.id] })
                    else onChange({ option_ids: on ? selection.option_ids.filter((x) => x !== o.id) : [...selection.option_ids, o.id] })
                  }}
                  onClick={() => {
                    // permite desmarcar rádio de produto opcional
                    if (p.kind === 'single' && on && !p.required) onChange({ option_ids: [] })
                  }}
                />
                <span className="option-name">{o.name}</span>
                <span className="option-price">{priceText(o.prices, customerType)}</span>
              </label>
            )
          })}
        </div>
      )}

      {p.kind === 'line' && <LinePicker lines={lines} selected={selection.line_ids} onChange={(ids) => onChange({ line_ids: ids })} limits={limits} max={p.max_qty} />}

      {issues.map((i) => <div key={i} className="field-error">{i}</div>)}
    </div>
  )
}

function LinePicker({ lines, selected, onChange, limits, max }: { lines: PhoneLine[]; selected: number[]; onChange: (ids: number[]) => void; limits: string; max: number }) {
  const [q, setQ] = useState('')
  const byId = new Map(lines.map((l) => [l.id, l]))
  const needle = q.trim().toLowerCase()
  const available = lines.filter((l) => !selected.includes(l.id) && (!needle || l.number.toLowerCase().includes(needle) || l.area.toLowerCase().includes(needle)))
  const full = max > 0 && selected.length >= max
  return (
    <div className="line-picker">
      <div className="chips">
        {selected.length === 0 && <span className="muted small">Nenhuma linha escolhida.</span>}
        {selected.map((id) => (
          <span key={id} className="chip">
            {byId.get(id)?.number ?? `#${id}`}
            <button type="button" onClick={() => onChange(selected.filter((x) => x !== id))} aria-label="Remover">×</button>
          </span>
        ))}
        {limits && <span className="muted small">{limits}</span>}
      </div>
      <input placeholder="Buscar número ou região…" value={q} onChange={(e) => setQ(e.target.value)} />
      <div className="line-list">
        {available.length === 0 && <div className="muted small pad">Nenhuma linha disponível{needle ? ' para essa busca' : ''}.</div>}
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
