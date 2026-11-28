import { useEffect, useMemo, useState } from 'react'
import { Bar, BarChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { api, errMsg } from '../../api'
import { useComercial } from './context'
import { Alert, Empty, Loading, PageHeader } from '../../components/ui'
import { brl, dateBR, pct, todayISO } from '../../format'
import type { Seller } from '../../types'

interface DashData {
  from: string
  to: string
  kpis: {
    created: number; drafts: number; sent: number; won: number; lost: number
    won_monthly: number; won_once: number; avg_ticket: number; avg_discount_bp: number
    pipeline_monthly: number; conversion_bp: number
  }
  sellers: {
    id: number; name: string; created: number; open: number; won: number; lost: number
    won_monthly: number; won_once: number; avg_ticket: number; avg_discount_bp: number; conversion_bp: number
  }[]
  series: { day: string; created: number; won: number; won_monthly: number }[]
  by_sale_type: { name: string; won: number; won_monthly: number }[]
  lost_reasons: { reason: string; count: number }[]
  lines: Record<string, number>
}

const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

function preset(name: string): { from: string; to: string } {
  const now = new Date()
  if (name === 'mes') return { from: iso(new Date(now.getFullYear(), now.getMonth(), 1)), to: todayISO() }
  if (name === 'mes-passado')
    return { from: iso(new Date(now.getFullYear(), now.getMonth() - 1, 1)), to: iso(new Date(now.getFullYear(), now.getMonth(), 0)) }
  if (name === '7d') return { from: iso(new Date(now.getTime() - 6 * 864e5)), to: todayISO() }
  if (name === '90d') return { from: iso(new Date(now.getTime() - 89 * 864e5)), to: todayISO() }
  return { from: iso(new Date(now.getTime() - 29 * 864e5)), to: todayISO() }
}

const PRESETS = [
  ['mes', 'Este mês'],
  ['mes-passado', 'Mês passado'],
  ['7d', '7 dias'],
  ['30d', '30 dias'],
  ['90d', '90 dias'],
] as const

const SERIES = 'var(--series-1)'
const shortDay = (d: string) => `${d.slice(8, 10)}/${d.slice(5, 7)}`
const compactBRL = (cents: number) =>
  (cents / 100).toLocaleString('pt-BR', { style: 'currency', currency: 'BRL', notation: 'compact', maximumFractionDigits: 1 })

function ChartTooltip({ active, payload, label, money, unit }: { active?: boolean; payload?: { value: number }[]; label?: string; money?: boolean; unit?: string }) {
  if (!active || !payload?.length) return null
  const v = payload[0].value
  return (
    <div className="chart-tooltip">
      <div className="muted small">{label ? dateBR(label) : ''}</div>
      <strong>{money ? brl(v) : `${v} ${unit ?? ''}`}</strong>
    </div>
  )
}

function DayBars({ data, dataKey, money, unit }: { data: DashData['series']; dataKey: 'won_monthly' | 'created'; money?: boolean; unit?: string }) {
  return (
    <ResponsiveContainer width="100%" height={220}>
      <BarChart data={data} margin={{ top: 8, right: 8, left: 0, bottom: 0 }} barCategoryGap={2}>
        <CartesianGrid vertical={false} stroke="var(--grid)" />
        <XAxis dataKey="day" tickFormatter={shortDay} tick={{ fontSize: 11, fill: 'var(--text-2)' }} tickLine={false} axisLine={{ stroke: 'var(--grid)' }} minTickGap={16} />
        <YAxis
          tickFormatter={(v: number) => (money ? compactBRL(v) : String(v))}
          tick={{ fontSize: 11, fill: 'var(--text-2)' }}
          tickLine={false}
          axisLine={false}
          width={money ? 64 : 32}
          allowDecimals={false}
        />
        <Tooltip cursor={{ fill: 'var(--hover)' }} content={<ChartTooltip money={money} unit={unit} />} />
        <Bar dataKey={dataKey} fill={SERIES} radius={[4, 4, 0, 0]} maxBarSize={28} />
      </BarChart>
    </ResponsiveContainer>
  )
}

function HBars({ rows }: { rows: { label: string; value: number; display: string }[] }) {
  const max = Math.max(1, ...rows.map((r) => r.value))
  return (
    <div className="hbars">
      {rows.map((r) => (
        <div className="hbar" key={r.label} title={`${r.label}: ${r.display}`}>
          <span className="hbar-label">{r.label}</span>
          <span className="hbar-track"><span className="hbar-fill" style={{ width: `${(r.value / max) * 100}%` }} /></span>
          <span className="hbar-value">{r.display}</span>
        </div>
      ))}
    </div>
  )
}

export default function Dashboard() {
  const { manager } = useComercial()
  const [range, setRange] = useState(preset('mes'))
  const [active, setActive] = useState<string>('mes')
  const [sellerId, setSellerId] = useState('')
  const [users, setUsers] = useState<Seller[]>([])
  const [data, setData] = useState<DashData | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    if (manager) api.get<Seller[]>('/comercial/vendedores').then(setUsers).catch(() => {})
  }, [manager])

  useEffect(() => {
    const p = new URLSearchParams({ from: range.from, to: range.to })
    if (sellerId) p.set('seller_id', sellerId)
    setError('')
    api.get<DashData>(`/comercial/dashboard?${p}`).then(setData).catch((e) => setError(errMsg(e)))
  }, [range, sellerId])

  const maxSeller = useMemo(() => Math.max(1, ...(data?.sellers.map((s) => s.won_monthly) ?? [1])), [data])

  return (
    <>
      <PageHeader title={manager ? 'Dashboard comercial' : 'Meu desempenho'} subtitle={data ? `${dateBR(data.from)} a ${dateBR(data.to)}` : undefined} />
      <div className="filters">
        <div className="segmented small">
          {PRESETS.map(([k, label]) => (
            <button key={k} className={active === k ? 'on' : ''} onClick={() => { setActive(k); setRange(preset(k)) }}>{label}</button>
          ))}
        </div>
        <label className="inline">De <input type="date" value={range.from} onChange={(e) => { setActive(''); setRange({ ...range, from: e.target.value }) }} /></label>
        <label className="inline">até <input type="date" value={range.to} onChange={(e) => { setActive(''); setRange({ ...range, to: e.target.value }) }} /></label>
        {manager && (
          <select value={sellerId} onChange={(e) => setSellerId(e.target.value)}>
            <option value="">Todos os vendedores</option>
            {users.map((u) => <option key={u.id} value={u.id}>{u.name}</option>)}
          </select>
        )}
      </div>
      {error && <Alert>{error}</Alert>}
      {!data ? (
        <Loading />
      ) : (
        <>
          <div className="kpis">
            <div className="kpi kpi-hero">
              <span>Receita mensal vendida</span>
              <strong>{brl(data.kpis.won_monthly)}</strong>
              <small>{data.kpis.won} venda(s) aprovada(s) · {brl(data.kpis.won_once)} em valores únicos</small>
            </div>
            <div className="kpi">
              <span>Conversão</span>
              <strong>{data.kpis.won + data.kpis.lost ? pct(data.kpis.conversion_bp) : '—'}</strong>
              <small>{data.kpis.won} aprovados · {data.kpis.lost} perdidos</small>
            </div>
            <div className="kpi">
              <span>Ticket médio</span>
              <strong>{data.kpis.won ? brl(data.kpis.avg_ticket) : '—'}</strong>
              <small>mensalidade por venda</small>
            </div>
            <div className="kpi">
              <span>Orçamentos criados</span>
              <strong>{data.kpis.created}</strong>
              <small>{data.kpis.drafts} rascunho(s) · {data.kpis.sent} enviado(s)</small>
            </div>
            <div className="kpi">
              <span>Em negociação</span>
              <strong>{brl(data.kpis.pipeline_monthly)}</strong>
              <small>mensal em aberto (todos os períodos)</small>
            </div>
            <div className="kpi">
              <span>Desconto médio</span>
              <strong>{data.kpis.won ? pct(data.kpis.avg_discount_bp) : '—'}</strong>
              <small>nas vendas aprovadas</small>
            </div>
          </div>

          <div className="grid-2">
            <section className="card">
              <h2>Receita mensal vendida por dia</h2>
              {data.kpis.won === 0 ? <Empty>Nenhuma venda aprovada no período.</Empty> : <DayBars data={data.series} dataKey="won_monthly" money />}
            </section>
            <section className="card">
              <h2>Orçamentos criados por dia</h2>
              {data.kpis.created === 0 ? <Empty>Nenhum orçamento criado no período.</Empty> : <DayBars data={data.series} dataKey="created" unit="orçamento(s)" />}
            </section>
          </div>

          {manager && (
            <section className="card flush">
              <h2 className="pad-h">Ranking de vendedores</h2>
              {data.sellers.length === 0 ? (
                <Empty>Nenhum vendedor cadastrado.</Empty>
              ) : (
                <table className="table">
                  <thead>
                    <tr>
                      <th>Vendedor</th>
                      <th className="num">Criados</th>
                      <th className="num">Em aberto</th>
                      <th className="num">Aprovados</th>
                      <th className="num">Perdidos</th>
                      <th className="num">Conversão</th>
                      <th>Receita mensal vendida</th>
                      <th className="num">Únicos</th>
                      <th className="num">Ticket médio</th>
                      <th className="num">Desc. médio</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.sellers.map((s) => (
                      <tr key={s.id}>
                        <td>{s.name}</td>
                        <td className="num">{s.created}</td>
                        <td className="num">{s.open}</td>
                        <td className="num">{s.won}</td>
                        <td className="num">{s.lost}</td>
                        <td className="num">{s.won + s.lost ? pct(s.conversion_bp) : '—'}</td>
                        <td>
                          <div className="inline-bar" title={brl(s.won_monthly)}>
                            <span style={{ width: `${(s.won_monthly / maxSeller) * 100}%` }} />
                            <em>{brl(s.won_monthly)}</em>
                          </div>
                        </td>
                        <td className="num">{brl(s.won_once)}</td>
                        <td className="num">{s.won ? brl(s.avg_ticket) : '—'}</td>
                        <td className="num">{s.won ? pct(s.avg_discount_bp) : '—'}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </section>
          )}

          <div className="grid-3">
            <section className="card">
              <h2>Vendas por tipo</h2>
              {data.by_sale_type.length === 0 ? (
                <Empty>Sem vendas no período.</Empty>
              ) : (
                <HBars rows={data.by_sale_type.map((t) => ({ label: t.name, value: t.won_monthly, display: `${brl(t.won_monthly)} · ${t.won}` }))} />
              )}
            </section>
            <section className="card">
              <h2>Motivos de perda</h2>
              {data.lost_reasons.length === 0 ? (
                <Empty>Nenhuma perda no período.</Empty>
              ) : (
                <HBars rows={data.lost_reasons.map((r) => ({ label: r.reason, value: r.count, display: String(r.count) }))} />
              )}
            </section>
            <section className="card">
              <h2>Estoque de linhas</h2>
              <dl className="stock">
                <div><dt>Disponíveis</dt><dd>{data.lines.disponivel ?? 0}</dd></div>
                <div><dt>Reservadas</dt><dd>{data.lines.reservado ?? 0}</dd></div>
                <div><dt>Vendidas</dt><dd>{data.lines.vendido ?? 0}</dd></div>
                <div><dt>Inativas</dt><dd>{data.lines.inativo ?? 0}</dd></div>
              </dl>
            </section>
          </div>
        </>
      )}
    </>
  )
}
