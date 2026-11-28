import { useEffect, useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { useComercial } from './context'
import { Alert, Badge, Empty, Loading, PageHeader } from '../../components/ui'
import { brl, dateBR } from '../../format'
import type { QuoteSummary, Seller } from '../../types'

export default function QuotesList() {
  const nav = useNavigate()
  const { manager } = useComercial()
  const [list, setList] = useState<QuoteSummary[] | null>(null)
  const [users, setUsers] = useState<Seller[]>([])
  const [error, setError] = useState('')
  const [f, setF] = useState({ status: '', seller_id: '', q: '', from: '', to: '' })

  useEffect(() => {
    if (manager) api.get<Seller[]>('/comercial/vendedores').then(setUsers).catch(() => {})
  }, [manager])

  useEffect(() => {
    const params = new URLSearchParams(Object.entries(f).filter(([, v]) => v))
    const t = setTimeout(() => {
      api.get<QuoteSummary[]>(`/comercial/quotes?${params}`).then(setList).catch((e) => setError(errMsg(e)))
    }, 200)
    return () => clearTimeout(t)
  }, [f])

  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF({ ...f, [k]: e.target.value })

  return (
    <>
      <PageHeader title="Orçamentos" actions={<Link className="btn btn-primary" to="/comercial/orcamentos/novo">+ Novo orçamento</Link>} />
      <div className="filters">
        <input placeholder="Cliente, documento ou código…" value={f.q} onChange={set('q')} />
        <select value={f.status} onChange={set('status')}>
          <option value="">Todos os status</option>
          <option value="rascunho">Rascunho</option>
          <option value="enviado">Enviado</option>
          <option value="aprovado">Aprovado</option>
          <option value="perdido">Perdido</option>
        </select>
        {manager && (
          <select value={f.seller_id} onChange={set('seller_id')}>
            <option value="">Todos os vendedores</option>
            {users.map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
          </select>
        )}
        <label className="inline">De <input type="date" value={f.from} onChange={set('from')} /></label>
        <label className="inline">até <input type="date" value={f.to} onChange={set('to')} /></label>
      </div>
      {error && <Alert>{error}</Alert>}
      {!list ? (
        <Loading />
      ) : list.length === 0 ? (
        <Empty>Nenhum orçamento encontrado.</Empty>
      ) : (
        <div className="card flush">
          <table className="table clickable">
            <thead>
              <tr>
                <th>Código</th><th>Cliente</th><th>Tipo</th>{manager && <th>Vendedor</th>}<th>Status</th>
                <th className="num">Mensal</th><th className="num">Único</th><th>Criado</th>
              </tr>
            </thead>
            <tbody>
              {list.map((q) => (
                <tr key={q.id} onClick={() => nav(`/comercial/orcamentos/${q.id}`)}>
                  <td><Link to={`/comercial/orcamentos/${q.id}`}>{q.code}</Link></td>
                  <td>
                    {q.customer_name || <span className="muted">sem nome</span>}
                    <div className="muted small">{q.customer_type.toUpperCase()} {q.customer_doc}</div>
                  </td>
                  <td>{q.sale_type_name}</td>
                  {manager && <td>{q.seller_name}</td>}
                  <td><Badge status={q.status} /></td>
                  <td className="num">{brl(q.total_monthly)}</td>
                  <td className="num">{brl(q.total_once)}</td>
                  <td>{dateBR(q.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
