import { useEffect, useState } from 'react'
import { api, errMsg } from '../../api'
import { Alert, Empty, Loading, PageHeader, PercentInput, Toggle } from '../../components/ui'
import { pct } from '../../format'
import type { Seller } from '../../types'

/** O gerente escolhe quais vendedores podem dar desconto e até quanto. */
export default function Sellers() {
  const [list, setList] = useState<Seller[] | null>(null)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState<number | null>(null)

  useEffect(() => {
    api.get<Seller[]>('/comercial/vendedores').then(setList).catch((e) => setError(errMsg(e)))
  }, [])

  const save = async (s: Seller) => {
    setError('')
    try {
      await api.put(`/comercial/vendedores/${s.id}`, { can_discount: s.can_discount, max_discount_bp: s.max_discount_bp })
      setSaved(s.id)
      setTimeout(() => setSaved((v) => (v === s.id ? null : v)), 2000)
    } catch (e) {
      setError(errMsg(e))
    }
  }
  const patch = (id: number, p: Partial<Seller>) => setList((l) => l?.map((s) => (s.id === id ? { ...s, ...p } : s)) ?? null)

  if (!list) return error ? <Alert>{error}</Alert> : <Loading />
  const sellers = list.filter((s) => s.functions.includes('vendedor'))
  return (
    <>
      <PageHeader
        title="Vendedores e descontos"
        subtitle="Escolha quem pode dar desconto e o limite de cada um. Gerentes e administradores não têm limite."
      />
      <Alert>{error}</Alert>
      {sellers.length === 0 ? (
        <Empty>Nenhum vendedor cadastrado. Peça ao administrador para marcar a função “Vendedor” em Pessoas.</Empty>
      ) : (
        <div className="card flush">
          <table className="table">
            <thead>
              <tr><th>Vendedor</th><th>Pode dar desconto</th><th>Desconto máximo</th><th /></tr>
            </thead>
            <tbody>
              {sellers.map((s) => (
                <tr key={s.id}>
                  <td><strong>{s.name}</strong><div className="muted small">{s.login}</div></td>
                  <td><Toggle checked={s.can_discount} onChange={(v) => patch(s.id, { can_discount: v })} label={s.can_discount ? 'Sim' : 'Não'} /></td>
                  <td style={{ maxWidth: 140 }}>
                    <PercentInput value={s.max_discount_bp} disabled={!s.can_discount} onChange={(bp) => patch(s.id, { max_discount_bp: bp })} />
                  </td>
                  <td className="num">
                    <button className="btn btn-sm" onClick={() => save(s)}>{saved === s.id ? 'Salvo ✓' : 'Salvar'}</button>
                    {!s.can_discount && <div className="muted small">sem desconto</div>}
                    {s.can_discount && <div className="muted small">até {pct(s.max_discount_bp)}</div>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
