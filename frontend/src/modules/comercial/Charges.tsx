import { useEffect, useState } from 'react'
import { api, errMsg } from '../../api'
import { Alert, Empty, Field, Modal, MoneyInput, PageHeader, PercentInput, Toggle } from '../../components/ui'
import { AUDIENCE_LABEL, brl, pct } from '../../format'
import type { Audience, Charge, SaleType } from '../../types'

const blank: Charge = { id: 0, name: '', kind: 'percent', base: 'monthly', value: 0, customer_type: 'ambos', sale_type_id: null, position: 0, active: true }

export default function Charges() {
  const [list, setList] = useState<Charge[]>([])
  const [types, setTypes] = useState<SaleType[]>([])
  const [edit, setEdit] = useState<Charge | null>(null)
  const [error, setError] = useState('')
  const [modalError, setModalError] = useState('')

  const load = () => api.get<Charge[]>('/comercial/charges').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
    api.get<SaleType[]>('/comercial/sale-types?all=1').then(setTypes).catch(() => {})
  }, [])

  const save = async () => {
    if (!edit) return
    try {
      if (edit.id) await api.put(`/comercial/charges/${edit.id}`, edit)
      else await api.post('/comercial/charges', edit)
      setEdit(null)
      load()
    } catch (e) {
      setModalError(errMsg(e))
    }
  }

  return (
    <>
      <PageHeader
        title="Impostos e encargos"
        subtitle="Só entram no orçamento os itens cadastrados e ativos aqui. Sem cadastro, nada aparece."
        actions={<button className="btn btn-primary" onClick={() => { setModalError(''); setEdit({ ...blank }) }}>+ Novo</button>}
      />
      {error && <Alert>{error}</Alert>}
      {list.length === 0 ? (
        <Empty>Nenhum imposto ou encargo cadastrado. Os orçamentos mostram apenas os produtos.</Empty>
      ) : (
        <div className="card flush">
          <table className="table">
            <thead><tr><th>Nome</th><th>Valor</th><th>Incide sobre</th><th>Público</th><th>Tipo de venda</th><th /></tr></thead>
            <tbody>
              {list.map((c) => (
                <tr key={c.id} className={c.active ? '' : 'inactive'}>
                  <td>{c.name}{!c.active && <span className="muted"> (inativo)</span>}</td>
                  <td>{c.kind === 'percent' ? pct(c.value) : brl(c.value)}</td>
                  <td>{c.base === 'monthly' ? 'Mensalidade (após desconto)' : 'Valores únicos'}</td>
                  <td>{AUDIENCE_LABEL[c.customer_type]}</td>
                  <td>{c.sale_type_id ? types.find((t) => t.id === c.sale_type_id)?.name ?? '—' : 'Todos'}</td>
                  <td className="num"><button className="btn btn-sm" onClick={() => { setModalError(''); setEdit({ ...c }) }}>Editar</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {edit && (
        <Modal
          title={edit.id ? 'Editar encargo' : 'Novo imposto/encargo'}
          onClose={() => setEdit(null)}
          footer={
            <>
              {edit.id > 0 && (
                <button className="btn btn-ghost-danger push-left" onClick={async () => {
                  if (!confirm('Excluir?')) return
                  await api.del(`/comercial/charges/${edit.id}`)
                  setEdit(null)
                  load()
                }}>Excluir</button>
              )}
              <button className="btn" onClick={() => setEdit(null)}>Cancelar</button>
              <button className="btn btn-primary" onClick={save}>Salvar</button>
            </>
          }
        >
          {modalError && <Alert>{modalError}</Alert>}
          <div className="form-grid">
            <div className="span-2"><Field label="Nome" hint="Ex.: ICMS, Taxa de ativação"><input autoFocus value={edit.name} onChange={(e) => setEdit({ ...edit, name: e.target.value })} /></Field></div>
            <Field label="Tipo">
              <select value={edit.kind} onChange={(e) => setEdit({ ...edit, kind: e.target.value as Charge['kind'], value: 0 })}>
                <option value="percent">Percentual</option>
                <option value="fixed">Valor fixo</option>
              </select>
            </Field>
            <Field label="Valor">
              {edit.kind === 'percent'
                ? <PercentInput value={edit.value} onChange={(v) => setEdit({ ...edit, value: v })} />
                : <MoneyInput value={edit.value} onChange={(v) => setEdit({ ...edit, value: v })} />}
            </Field>
            <Field label="Incide sobre">
              <select value={edit.base} onChange={(e) => setEdit({ ...edit, base: e.target.value as Charge['base'] })}>
                <option value="monthly">Mensalidade</option>
                <option value="once">Valores únicos</option>
              </select>
            </Field>
            <Field label="Público">
              <select value={edit.customer_type} onChange={(e) => setEdit({ ...edit, customer_type: e.target.value as Audience })}>
                {Object.entries(AUDIENCE_LABEL).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
              </select>
            </Field>
            <Field label="Tipo de venda">
              <select value={edit.sale_type_id ?? 0} onChange={(e) => setEdit({ ...edit, sale_type_id: Number(e.target.value) || null })}>
                <option value={0}>Todos</option>
                {types.map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
              </select>
            </Field>
            <Toggle checked={edit.active} onChange={(v) => setEdit({ ...edit, active: v })} label="Ativo" />
          </div>
        </Modal>
      )}
    </>
  )
}
