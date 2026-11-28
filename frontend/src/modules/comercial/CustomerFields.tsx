import { useEffect, useState } from 'react'
import { api, errMsg } from '../../api'
import { Alert, Field, Modal, PageHeader, Toggle } from '../../components/ui'
import type { CustomerField, CustomerType } from '../../types'

const TYPES: Record<string, string> = {
  text: 'Texto', textarea: 'Texto longo', number: 'Número', email: 'E-mail', phone: 'Telefone',
  cpf: 'CPF (validado)', cnpj: 'CNPJ (validado)', cep: 'CEP', date: 'Data', select: 'Lista de opções',
}

const slug = (s: string) =>
  s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '').replace(/^(\d)/, 'c_$1').slice(0, 40)

export default function CustomerFields() {
  const [list, setList] = useState<CustomerField[]>([])
  const [edit, setEdit] = useState<CustomerField | null>(null)
  const [optionsText, setOptionsText] = useState('')
  const [error, setError] = useState('')
  const [modalError, setModalError] = useState('')

  const load = () => api.get<CustomerField[]>('/comercial/customer-fields?all=1').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
  }, [])

  const open = (f: CustomerField) => {
    setModalError('')
    setEdit(f)
    setOptionsText(f.options.join('\n'))
  }

  const save = async () => {
    if (!edit) return
    const body = { ...edit, options: optionsText.split('\n').map((s) => s.trim()).filter(Boolean) }
    try {
      if (edit.id) await api.put(`/comercial/customer-fields/${edit.id}`, body)
      else await api.post('/comercial/customer-fields', body)
      setEdit(null)
      load()
    } catch (e) {
      setModalError(errMsg(e))
    }
  }

  const column = (ct: CustomerType) => {
    const fields = list.filter((f) => f.customer_type === ct)
    return (
      <section className="card flush">
        <div className="card-head pad-h">
          <h2>{ct === 'pf' ? 'Pessoa física' : 'Pessoa jurídica'}</h2>
          <button
            className="btn btn-sm"
            onClick={() => open({ id: 0, customer_type: ct, field_key: '', label: '', field_type: 'text', options: [], required: false, position: (fields.at(-1)?.position ?? 0) + 10, active: true })}
          >
            + Campo
          </button>
        </div>
        <table className="table">
          <tbody>
            {fields.map((f) => (
              <tr key={f.id} className={f.active ? '' : 'inactive'}>
                <td>
                  <strong>{f.label}</strong>{f.required && <span className="req"> *</span>}
                  <div className="muted small">{TYPES[f.field_type]} · {f.field_key}{!f.active && ' · inativo'}</div>
                </td>
                <td className="num"><button className="btn btn-sm" onClick={() => open({ ...f })}>Editar</button></td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    )
  }

  return (
    <>
      <PageHeader title="Campos do cliente" subtitle="Dados que o vendedor preenche para PF e para PJ. Obrigatórios são exigidos para enviar ou aprovar." />
      {error && <Alert>{error}</Alert>}
      <div className="grid-2">
        {column('pf')}
        {column('pj')}
      </div>
      {edit && (
        <Modal
          title={edit.id ? `Editar campo` : `Novo campo ${edit.customer_type.toUpperCase()}`}
          onClose={() => setEdit(null)}
          footer={
            <>
              {edit.id > 0 && (
                <button className="btn btn-ghost-danger push-left" onClick={async () => {
                  if (!confirm('Excluir o campo? Dados já salvos nos orçamentos continuam lá.')) return
                  await api.del(`/comercial/customer-fields/${edit.id}`)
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
            <Field label="Rótulo">
              <input autoFocus value={edit.label} onChange={(e) => setEdit({ ...edit, label: e.target.value, field_key: edit.id ? edit.field_key : slug(e.target.value) })} />
            </Field>
            <Field label="Chave interna" hint="Usada na integração; evite mudar depois">
              <input value={edit.field_key} onChange={(e) => setEdit({ ...edit, field_key: e.target.value })} />
            </Field>
            <Field label="Tipo">
              <select value={edit.field_type} onChange={(e) => setEdit({ ...edit, field_type: e.target.value })}>
                {Object.entries(TYPES).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
              </select>
            </Field>
            <Field label="Ordem" hint="Menor aparece primeiro">
              <input type="number" value={edit.position} onChange={(e) => setEdit({ ...edit, position: Number(e.target.value) || 0 })} />
            </Field>
            {edit.field_type === 'select' && (
              <div className="span-2">
                <Field label="Opções (uma por linha)"><textarea rows={4} value={optionsText} onChange={(e) => setOptionsText(e.target.value)} /></Field>
              </div>
            )}
            <Toggle checked={edit.required} onChange={(v) => setEdit({ ...edit, required: v })} label="Obrigatório" />
            <Toggle checked={edit.active} onChange={(v) => setEdit({ ...edit, active: v })} label="Ativo" />
          </div>
        </Modal>
      )}
    </>
  )
}
