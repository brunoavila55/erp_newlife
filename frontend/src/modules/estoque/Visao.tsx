import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Loading, PageHeader } from '../../components/ui'
import { isAdmin, useSession } from '../../session'

interface CityStats {
  city_id: number
  city: string
  routers_in_stock: number
  routers_with_tech: number
  sims_in_stock: number
  sims_with_tech: number
  inbound_transit: number
  outbound_transit: number
  batches_waiting: number
  photos_pending: number
  old_items: number
  low_materials: number
}

/** Visão geral: o que pede ação primeiro, depois os saldos. */
export default function Visao() {
  const { user, cidade, setCidade } = useSession()
  const [data, setData] = useState<{ city_id: number; cities: CityStats[] } | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<{ city_id: number; cities: CityStats[] }>('/estoque/visao').then(setData).catch((e) => setError(errMsg(e)))
  }, [cidade])
  if (!data) return error ? <Alert>{error}</Alert> : <Loading />
  const current = data.cities.find((c) => c.city_id === data.city_id) ?? data.cities[0]
  const others = data.cities.filter((c) => c !== current)
  return (
    <>
      <PageHeader title="Estoque" subtitle={current ? `Operando em ${current.city}` : undefined} />
      {current && (
        <>
          <div className="action-row">
            <ActionCard to="/estoque/lotes" n={current.batches_waiting} label="lote(s) para conferir" urgent />
            <ActionCard to="/estoque/remessas?filtro=receber" n={current.inbound_transit} label="item(ns) chegando de outras cidades" urgent />
            <ActionCard to="/estoque/tecnicos" n={current.old_items} label="roteador(es) com técnico há +7 dias" urgent />
            <ActionCard to="/estoque/materiais" n={current.low_materials} label="material(is) abaixo do mínimo" urgent />
            {isAdmin(user) && <ActionCard to="/estoque/revisao" n={current.photos_pending} label="foto(s) aguardando identificação" urgent />}
          </div>
          <StatsCard s={current} />
        </>
      )}
      {others.length > 0 && (
        <>
          <h3>Outras cidades</h3>
          <div className="grid-3">
            {others.map((c) => (
              <div key={c.city_id} className="card">
                <div className="card-head">
                  <h2>{c.city}</h2>
                  <button className="btn btn-sm" onClick={() => setCidade(c.city_id)}>Operar nesta cidade</button>
                </div>
                <MiniStats s={c} />
              </div>
            ))}
          </div>
        </>
      )}
    </>
  )
}

function ActionCard({ to, n, label, urgent }: { to: string; n: number; label: string; urgent?: boolean }) {
  return (
    <Link to={to} className={'action-card' + (urgent && n > 0 ? ' attention' : '')}>
      <strong>{n}</strong>
      <span>{label}</span>
    </Link>
  )
}

function StatsCard({ s }: { s: CityStats }) {
  return (
    <div className="grid-2">
      <div className="card">
        <h2>Roteadores</h2>
        <dl className="stock">
          <div><dt>No estoque</dt><dd>{s.routers_in_stock}</dd></div>
          <div><dt>Com técnicos</dt><dd>{s.routers_with_tech}</dd></div>
        </dl>
      </div>
      <div className="card">
        <h2>Chips</h2>
        <dl className="stock">
          <div><dt>No estoque</dt><dd>{s.sims_in_stock}</dd></div>
          <div><dt>Com técnicos</dt><dd>{s.sims_with_tech}</dd></div>
        </dl>
      </div>
      <div className="card">
        <h2>Em trânsito</h2>
        <dl className="stock">
          <div><dt>Chegando</dt><dd>{s.inbound_transit}</dd></div>
          <div><dt>Saindo</dt><dd>{s.outbound_transit}</dd></div>
        </dl>
      </div>
    </div>
  )
}

function MiniStats({ s }: { s: CityStats }) {
  return (
    <dl className="kv">
      <dt>Roteadores no estoque</dt><dd>{s.routers_in_stock}</dd>
      <dt>Roteadores com técnicos</dt><dd>{s.routers_with_tech}</dd>
      <dt>Chips no estoque</dt><dd>{s.sims_in_stock}</dd>
      <dt>Lotes para conferir</dt><dd>{s.batches_waiting}</dd>
      <dt>Chegando</dt><dd>{s.inbound_transit}</dd>
    </dl>
  )
}
