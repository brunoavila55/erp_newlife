import { useEffect, useState } from 'react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Loading, PageHeader } from '../../components/ui'
import { dateTime } from '../../util'

interface Notification {
  visit_id: number
  kind: 'chegada' | 'saida'
  vehicle: string
  color: string
  pop: string
  at: string
  arrived_at: string
  left_at: string | null
  unread: boolean
}

const minutes = (a: string, b: string) => Math.round((new Date(b).getTime() - new Date(a).getTime()) / 60000)

/** Chegadas e saídas da frota nos POPs. Abrir a página marca tudo como visto. */
export default function Notificacoes() {
  const [days, setDays] = useState(7)
  const [list, setList] = useState<Notification[] | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<Notification[]>(`/notificacoes?dias=${days}`).then((l) => {
      setList(l)
      api.post('/notificacoes/vistas').then(() => window.dispatchEvent(new Event('erp:notificacoes'))).catch(() => {})
    }).catch((e) => setError(errMsg(e)))
  }, [days])
  return (
    <>
      <PageHeader title="Notificações" subtitle="Chegadas e saídas dos veículos nos POPs."
        actions={
          <select className="compact" value={days} onChange={(e) => setDays(Number(e.target.value))}>
            <option value={1}>Hoje e ontem</option><option value={7}>7 dias</option><option value={30}>30 dias</option>
          </select>
        } />
      <Alert>{error}</Alert>
      {!list ? <Loading /> : list.length === 0 ? <Empty>Nenhuma chegada ou saída no período.</Empty> : (
        <div className="card flush">
          <table className="table">
            <tbody>
              {list.map((n) => (
                <tr key={n.kind + n.visit_id} className={n.unread ? 'highlight' : ''}>
                  <td style={{ width: 1 }}><i className="swatch" style={{ background: n.color }} /></td>
                  <td><strong>{n.vehicle}</strong> {n.kind === 'chegada' ? 'chegou em' : 'saiu de'} <strong>{n.pop}</strong></td>
                  <td>{dateTime(n.at)}</td>
                  <td className="small muted">{n.kind === 'saida' && n.left_at ? `ficou ${minutes(n.arrived_at, n.left_at)} min` : n.left_at ? '' : <Badge kind="info">ainda lá</Badge>}</td>
                  <td>{n.unread && <Badge kind="info">nova</Badge>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
