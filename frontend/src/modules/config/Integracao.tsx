import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Badge, PageHeader } from '../../components/ui'
import { dateTimeBR } from '../../format'

interface ErpInfo {
  status: { provider: string; enabled: boolean; configured: boolean }
  outbox: { id: number; quote_id: number; quote_code: string; event: string; status: string; attempts: number; last_error: string; external_ref: string; created_at: string; processed_at: string | null }[]
}

export default function Integration() {
  const [info, setInfo] = useState<ErpInfo | null>(null)
  const [test, setTest] = useState<{ ok: boolean; message: string } | null>(null)
  const [error, setError] = useState('')

  const load = () => api.get<ErpInfo>('/integracoes/erp').then(setInfo).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
  }, [])

  return (
    <>
      <PageHeader title="Integração MK Solutions" />
      {error && <Alert>{error}</Alert>}
      <section className="card">
        <h2>Situação</h2>
        {info && (
          <p>
            {info.status.enabled ? <strong>Habilitada</strong> : <strong>Desabilitada</strong>}
            {' · '}
            {info.status.enabled ? 'Vendas aprovadas são enviadas ao MK a cada minuto.' : 'Vendas aprovadas ficam na fila abaixo até a integração ser ligada.'}
          </p>
        )}
        <p className="muted small">
          Para ligar: preencha <code>MK_ENABLED=true</code>, <code>MK_BASE_URL</code>, <code>MK_SERVICE_CODE</code>, <code>MK_USER_ACCESS_TOKEN</code> e{' '}
          <code>MK_WEBSERVICE_COUNTER_PASSWORD</code> no <code>.env</code> do servidor e recrie o container da API. O cadastro de cliente/contrato no MK
          ainda precisa ser mapeado (ver README).
        </p>
        <button className="btn" onClick={() => api.post<{ ok: boolean; message: string }>('/integracoes/erp/test').then(setTest).catch((e) => setError(errMsg(e)))}>
          Testar autenticação no MK
        </button>
        {test && <Alert kind={test.ok ? 'success' : 'warning'}>{test.message}</Alert>}
      </section>
      <section className="card flush">
        <h2 className="pad-h">Fila de envio</h2>
        <table className="table">
          <thead><tr><th>Orçamento</th><th>Evento</th><th>Status</th><th>Tentativas</th><th>Criado</th><th>Processado</th><th /></tr></thead>
          <tbody>
            {info?.outbox.map((o) => (
              <tr key={o.id}>
                <td><Link to={`/comercial/orcamentos/${o.quote_id}`}>{o.quote_code}</Link></td>
                <td>{o.event}</td>
                <td><Badge status={o.status} />{o.last_error && <div className="muted small">{o.last_error}</div>}{o.external_ref && <div className="small">MK: {o.external_ref}</div>}</td>
                <td>{o.attempts}</td>
                <td>{dateTimeBR(o.created_at)}</td>
                <td>{dateTimeBR(o.processed_at)}</td>
                <td className="num">
                  {o.status === 'erro' && (
                    <button className="btn btn-sm" onClick={() => api.post(`/integracoes/erp/outbox/${o.id}/retry`).then(load).catch((e) => setError(errMsg(e)))}>Reenviar</button>
                  )}
                </td>
              </tr>
            ))}
            {info?.outbox.length === 0 && <tr><td colSpan={7} className="muted">Nenhuma venda aprovada ainda.</td></tr>}
          </tbody>
        </table>
      </section>
    </>
  )
}
