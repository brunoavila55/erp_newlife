import { useEffect, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Field, Loading, Modal, MoneyInput, PageHeader, Toggle } from '../../components/ui'
import { AUDIENCE_LABEL, brl, KIND_LABEL } from '../../format'
import type { Audience, Cost, Prices, Product, ProductKind, ProductOption, SaleType } from '../../types'

const zero: Prices = { pf_monthly: 0, pj_monthly: 0, pf_once: 0, pj_once: 0 }
const noCost: Cost = { monthly: 0, once: 0 }
const newOption = (): ProductOption => ({ id: 0, name: '', prices: { ...zero }, costs: { ...noCost }, mk_code: '', position: 0, active: true })

const newProduct = (saleTypeId: number, position: number): Product => ({
  id: 0, sale_type_id: saleTypeId, name: '', description: '', kind: 'quantity', customer_type: 'ambos', required: false,
  min_qty: 0, max_qty: 0, included_qty: 0, prices: { ...zero }, costs: { ...noCost }, mk_code: '', position, active: true, options: [],
})

const KIND_HELP: Record<ProductKind, string> = {
  line: 'O vendedor escolhe números do estoque de linhas. Preço por linha.',
  quantity: 'O vendedor informa uma quantidade (ex.: ramais). Preço por unidade.',
  single: 'O vendedor escolhe UMA opção (ex.: pacote de minutos). Cada opção tem seu preço.',
  multi: 'O vendedor pode marcar VÁRIAS opções (ex.: adicionais). Cada opção tem seu preço.',
  boolean: 'Marcar ou não (ex.: gravação de chamadas). Preço fixo.',
}

function PriceGrid({ value, onChange }: { value: Prices; onChange: (p: Prices) => void }) {
  return (
    <table className="price-grid">
      <thead><tr><th /><th>Mensal</th><th>Único (instalação/adesão)</th></tr></thead>
      <tbody>
        <tr>
          <th>PF</th>
          <td><MoneyInput value={value.pf_monthly} onChange={(v) => onChange({ ...value, pf_monthly: v })} /></td>
          <td><MoneyInput value={value.pf_once} onChange={(v) => onChange({ ...value, pf_once: v })} /></td>
        </tr>
        <tr>
          <th>PJ</th>
          <td><MoneyInput value={value.pj_monthly} onChange={(v) => onChange({ ...value, pj_monthly: v })} /></td>
          <td><MoneyInput value={value.pj_once} onChange={(v) => onChange({ ...value, pj_once: v })} /></td>
        </tr>
      </tbody>
    </table>
  )
}

/** Custo interno da empresa por unidade. Não aparece para o vendedor nem no PDF. */
function CostGrid({ value, onChange }: { value: Cost; onChange: (c: Cost) => void }) {
  return (
    <div className="form-grid cost-grid">
      <Field label="Custo mensal"><MoneyInput value={value.monthly} onChange={(v) => onChange({ ...value, monthly: v })} /></Field>
      <Field label="Custo único"><MoneyInput value={value.once} onChange={(v) => onChange({ ...value, once: v })} /></Field>
    </div>
  )
}

const priceSummary = (p: Prices) => `PF ${brl(p.pf_monthly)} · PJ ${brl(p.pj_monthly)}`
const costSummary = (c: Cost) =>
  [c.monthly > 0 && `${brl(c.monthly)}/mês`, c.once > 0 && `${brl(c.once)} único`].filter(Boolean).join(' + ') || '—'

export default function SaleTypeEdit() {
  const { id } = useParams()
  const nav = useNavigate()
  const [st, setSt] = useState<SaleType | null>(null)
  const [editing, setEditing] = useState<Product | null>(null)
  const [error, setError] = useState('')
  const [flash, setFlash] = useState('')
  const [modalError, setModalError] = useState('')

  useEffect(() => {
    api.get<SaleType>(`/comercial/sale-types/${id}`).then(setSt).catch((e) => setError(errMsg(e)))
  }, [id])

  if (error && !st) return <Alert>{error}</Alert>
  if (!st) return <Loading />

  const saveType = async () => {
    setError('')
    try {
      setSt(await api.put<SaleType>(`/comercial/sale-types/${st.id}`, st))
      setFlash('Tipo de venda salvo.')
    } catch (e) {
      setError(errMsg(e))
    }
  }

  const saveProduct = async () => {
    if (!editing) return
    setModalError('')
    try {
      const updated = editing.id
        ? await api.put<SaleType>(`/comercial/products/${editing.id}`, editing)
        : await api.post<SaleType>(`/comercial/sale-types/${st.id}/products`, editing)
      setSt({ ...updated, name: st.name, description: st.description, active: st.active, fidelity_months: st.fidelity_months, fidelity_penalty_cents: st.fidelity_penalty_cents, fidelity_notes: st.fidelity_notes, mk_code: st.mk_code })
      setEditing(null)
      setFlash('Produto salvo.')
    } catch (e) {
      setModalError(errMsg(e))
    }
  }

  const move = async (p: Product, dir: -1 | 1) => {
    const list = [...st.products]
    const i = list.findIndex((x) => x.id === p.id)
    const j = i + dir
    if (j < 0 || j >= list.length) return
    ;[list[i], list[j]] = [list[j], list[i]]
    try {
      for (let k = 0; k < list.length; k++) {
        if (list[k].position !== k * 10) await api.put(`/comercial/products/${list[k].id}`, { ...list[k], position: k * 10 })
      }
      setSt(await api.get<SaleType>(`/comercial/sale-types/${st.id}`))
    } catch (e) {
      setError(errMsg(e))
    }
  }

  const setOpt = (i: number, change: Partial<ProductOption>) =>
    editing && setEditing({ ...editing, options: editing.options.map((o, k) => (k === i ? { ...o, ...change } : o)) })

  return (
    <>
      <PageHeader
        title={st.name}
        subtitle={<Link to="/comercial/catalogo">← Tipos de venda</Link>}
        actions={
          <button
            className="btn btn-ghost-danger"
            onClick={async () => {
              if (!confirm(`Excluir o tipo de venda "${st.name}" e todos os produtos?`)) return
              try {
                await api.del(`/comercial/sale-types/${st.id}`)
                nav('/comercial/catalogo')
              } catch (e) {
                setError(errMsg(e))
              }
            }}
          >
            Excluir
          </button>
        }
      />
      {error && <Alert>{error}</Alert>}
      {flash && <Alert kind="success">{flash}</Alert>}

      <section className="card">
        <h2>Dados do tipo de venda</h2>
        <div className="form-grid">
          <Field label="Nome"><input value={st.name} onChange={(e) => setSt({ ...st, name: e.target.value })} /></Field>
          <Field label="Descrição (aparece para o vendedor)"><input value={st.description} onChange={(e) => setSt({ ...st, description: e.target.value })} /></Field>
          <Field label="Fidelidade (meses)" hint="Deixe 0 para não exibir fidelidade">
            <input
              type="number"
              min={0}
              value={st.fidelity_months ?? 0}
              onChange={(e) => setSt({ ...st, fidelity_months: Number(e.target.value) || null })}
            />
          </Field>
          <Field label="Multa por cancelamento" hint="Deixe 0 para não exibir">
            <MoneyInput value={st.fidelity_penalty_cents ?? 0} onChange={(v) => setSt({ ...st, fidelity_penalty_cents: v || null })} disabled={!st.fidelity_months} />
          </Field>
          <div className="span-2">
            <Field label="Observação da fidelidade (opcional)">
              <input value={st.fidelity_notes} onChange={(e) => setSt({ ...st, fidelity_notes: e.target.value })} disabled={!st.fidelity_months} />
            </Field>
          </div>
          <Field label="Código no MK (plano/serviço)" hint="Para a integração futura">
            <input value={st.mk_code} onChange={(e) => setSt({ ...st, mk_code: e.target.value })} />
          </Field>
          <Toggle checked={st.active} onChange={(v) => setSt({ ...st, active: v })} label="Disponível para os vendedores" />
        </div>
        <button className="btn btn-primary" onClick={saveType}>Salvar dados</button>
      </section>

      <section className="card flush">
        <div className="card-head pad-h">
          <h2>Produtos do formulário</h2>
          <button className="btn btn-primary" onClick={() => { setModalError(''); setEditing(newProduct(st.id, st.products.length * 10)) }}>+ Produto</button>
        </div>
        <table className="table">
          <thead><tr><th /><th>Produto</th><th>Tipo</th><th>Público</th><th>Preço</th><th>Custo</th><th>Regras</th><th /></tr></thead>
          <tbody>
            {st.products.map((p, i) => (
              <tr key={p.id} className={p.active ? '' : 'inactive'}>
                <td className="order">
                  <button className="btn-icon" disabled={i === 0} onClick={() => move(p, -1)} aria-label="Subir">↑</button>
                  <button className="btn-icon" disabled={i === st.products.length - 1} onClick={() => move(p, 1)} aria-label="Descer">↓</button>
                </td>
                <td><strong>{p.name}</strong>{!p.active && <span className="muted"> (inativo)</span>}<div className="muted small">{p.description}</div></td>
                <td>{KIND_LABEL[p.kind]}</td>
                <td>{AUDIENCE_LABEL[p.customer_type]}</td>
                <td className="small">
                  {p.kind === 'single' || p.kind === 'multi' ? `${p.options.length} opção(ões)` : priceSummary(p.prices)}
                </td>
                <td className="small">{p.kind === 'single' || p.kind === 'multi' ? 'por opção' : costSummary(p.costs)}</td>
                <td className="small">
                  {[p.required && 'obrigatório', p.min_qty && `mín ${p.min_qty}`, p.max_qty && `máx ${p.max_qty}`, p.included_qty && `${p.included_qty} incluso(s)`].filter(Boolean).join(' · ')}
                </td>
                <td className="num"><button className="btn btn-sm" onClick={() => { setModalError(''); setEditing(structuredClone(p)) }}>Editar</button></td>
              </tr>
            ))}
            {st.products.length === 0 && <tr><td colSpan={8} className="muted">Nenhum produto. Clique em "+ Produto".</td></tr>}
          </tbody>
        </table>
      </section>

      {editing && (
        <Modal
          wide
          title={editing.id ? `Editar ${editing.name}` : 'Novo produto'}
          onClose={() => setEditing(null)}
          footer={
            <>
              {editing.id > 0 && (
                <button
                  className="btn btn-ghost-danger push-left"
                  onClick={async () => {
                    if (!confirm('Excluir este produto? Orçamentos já salvos mantêm os valores.')) return
                    await api.del(`/comercial/products/${editing.id}`)
                    setSt(await api.get<SaleType>(`/comercial/sale-types/${st.id}`))
                    setEditing(null)
                  }}
                >
                  Excluir produto
                </button>
              )}
              <button className="btn" onClick={() => setEditing(null)}>Cancelar</button>
              <button className="btn btn-primary" onClick={saveProduct}>Salvar produto</button>
            </>
          }
        >
          {modalError && <Alert>{modalError}</Alert>}
          <div className="form-grid">
            <Field label="Nome"><input autoFocus value={editing.name} onChange={(e) => setEditing({ ...editing, name: e.target.value })} /></Field>
            <Field label="Como o vendedor preenche" hint={KIND_HELP[editing.kind]}>
              <select
                value={editing.kind}
                onChange={(e) => {
                  const kind = e.target.value as ProductKind
                  const needsOpts = kind === 'single' || kind === 'multi'
                  setEditing({ ...editing, kind, options: needsOpts && editing.options.length === 0 ? [newOption()] : editing.options })
                }}
              >
                {Object.entries(KIND_LABEL).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
              </select>
            </Field>
            <div className="span-2">
              <Field label="Descrição (opcional, aparece para o vendedor)"><input value={editing.description} onChange={(e) => setEditing({ ...editing, description: e.target.value })} /></Field>
            </div>
            <Field label="Disponível para">
              <select value={editing.customer_type} onChange={(e) => setEditing({ ...editing, customer_type: e.target.value as Audience })}>
                {Object.entries(AUDIENCE_LABEL).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
              </select>
            </Field>
            <Field label="Código no MK" hint="Para a integração futura">
              <input value={editing.mk_code} onChange={(e) => setEditing({ ...editing, mk_code: e.target.value })} />
            </Field>
            <Toggle checked={editing.required} onChange={(v) => setEditing({ ...editing, required: v })} label="Obrigatório" />
            <Toggle checked={editing.active} onChange={(v) => setEditing({ ...editing, active: v })} label="Ativo" />
          </div>

          {(editing.kind === 'line' || editing.kind === 'quantity') && (
            <div className="form-grid three">
              <Field label="Quantidade mínima"><input type="number" min={0} value={editing.min_qty} onChange={(e) => setEditing({ ...editing, min_qty: Number(e.target.value) || 0 })} /></Field>
              <Field label="Quantidade máxima" hint="0 = sem limite"><input type="number" min={0} value={editing.max_qty} onChange={(e) => setEditing({ ...editing, max_qty: Number(e.target.value) || 0 })} /></Field>
              <Field label="Inclusas sem custo" hint="Ex.: 1º ramal grátis"><input type="number" min={0} value={editing.included_qty} onChange={(e) => setEditing({ ...editing, included_qty: Number(e.target.value) || 0 })} /></Field>
            </div>
          )}

          {(editing.kind === 'line' || editing.kind === 'quantity' || editing.kind === 'boolean') && (
            <>
              <h3>Preço {editing.kind === 'boolean' ? '' : 'por unidade'}</h3>
              <PriceGrid value={editing.prices} onChange={(prices) => setEditing({ ...editing, prices })} />
              <h3>Custo interno {editing.kind === 'boolean' ? '' : 'por unidade'}</h3>
              <CostGrid value={editing.costs} onChange={(costs) => setEditing({ ...editing, costs })} />
            </>
          )}

          {(editing.kind === 'single' || editing.kind === 'multi') && (
            <>
              <h3>Opções</h3>
              <div className="option-editor">
                {editing.options.map((o, i) => (
                  <div className="option-row" key={i}>
                    <div className="option-row-head">
                      <input placeholder="Nome da opção" value={o.name} onChange={(e) => setOpt(i, { name: e.target.value })} />
                      <input placeholder="Código MK" className="short" value={o.mk_code} onChange={(e) => setOpt(i, { mk_code: e.target.value })} />
                      <Toggle checked={o.active} onChange={(v) => setOpt(i, { active: v })} label="Ativa" />
                      <button className="btn-icon" aria-label="Remover opção" onClick={() => setEditing({ ...editing, options: editing.options.filter((_, k) => k !== i) })}>×</button>
                    </div>
                    <PriceGrid value={o.prices} onChange={(prices) => setOpt(i, { prices })} />
                    <CostGrid value={o.costs} onChange={(costs) => setOpt(i, { costs })} />
                  </div>
                ))}
              </div>
              <button className="btn btn-sm" onClick={() => setEditing({ ...editing, options: [...editing.options, newOption()] })}>
                + Opção
              </button>
            </>
          )}
        </Modal>
      )}
    </>
  )
}
