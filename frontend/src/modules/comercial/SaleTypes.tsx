import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Empty, Field, Modal, PageHeader } from '../../components/ui'
import type { SaleType } from '../../types'

export default function SaleTypes() {
  const nav = useNavigate()
  const [list, setList] = useState<SaleType[] | null>(null)
  const [error, setError] = useState('')
  const [creating, setCreating] = useState(false)
  const [name, setName] = useState('')

  useEffect(() => {
    api.get<SaleType[]>('/comercial/sale-types?all=1').then(setList).catch((e) => setError(errMsg(e)))
  }, [])

  return (
    <>
      <PageHeader
        title="Tipos de venda"
        subtitle="Cada tipo de venda é um formulário: o admin define os produtos, preços PF/PJ e regras."
        actions={<button className="btn btn-primary" onClick={() => setCreating(true)}>+ Novo tipo de venda</button>}
      />
      {error && <Alert>{error}</Alert>}
      {list && list.length === 0 && <Empty>Nenhum tipo de venda cadastrado.</Empty>}
      <div className="type-grid">
        {list?.map((t) => (
          <Link key={t.id} to={`/comercial/catalogo/${t.id}`} className={'card type-card' + (t.active ? '' : ' inactive')}>
            <strong>{t.name}</strong>
            <span className="muted small">{t.description}</span>
            <span className="small">
              {t.products.length} produto(s)
              {t.fidelity_months ? ` · fidelidade ${t.fidelity_months} meses` : ''}
              {!t.active && ' · desativado'}
            </span>
          </Link>
        ))}
      </div>
      {creating && (
        <Modal
          title="Novo tipo de venda"
          onClose={() => setCreating(false)}
          footer={
            <button
              className="btn btn-primary"
              disabled={!name.trim()}
              onClick={async () => {
                try {
                  const t = await api.post<SaleType>('/comercial/sale-types', { name, description: '', active: true, fidelity_notes: '', mk_code: '', position: (list?.length ?? 0) * 10 })
                  nav(`/comercial/catalogo/${t.id}`)
                } catch (e) {
                  setError(errMsg(e))
                  setCreating(false)
                }
              }}
            >
              Criar e adicionar produtos
            </button>
          }
        >
          <Field label="Nome" hint="Ex.: Internet Fibra, PABX em nuvem, Telefonia fixa">
            <input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </Modal>
      )}
    </>
  )
}
