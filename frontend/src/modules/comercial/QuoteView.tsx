import { useCallback, useEffect, useState } from 'react'
import { Link, useLocation, useNavigate, useParams } from 'react-router-dom'
import { api, ApiError, errMsg } from '../../api'
import { useComercial } from './context'
import QuoteTotals from './QuoteTotals'
import { Alert, Badge, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { dateBR, dateTimeBR, STATUS_LABEL } from '../../format'
import type { CustomerField, QuoteDetail } from '../../types'

const LOST_REASONS = ['Preço', 'Escolheu concorrente', 'Sem viabilidade técnica', 'Desistiu', 'Sem retorno do cliente']

export default function QuoteView() {
  const { id } = useParams()
  const nav = useNavigate()
  const location = useLocation()
  const { settings } = useComercial()
  const [q, setQ] = useState<QuoteDetail | null>(null)
  const [fields, setFields] = useState<CustomerField[]>([])
  const [flash, setFlash] = useState<string>((location.state as { flash?: string } | null)?.flash ?? '')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [lostOpen, setLostOpen] = useState(false)
  const [confirmApprove, setConfirmApprove] = useState(false)
  const [reason, setReason] = useState('')

  const load = useCallback(async () => {
    const quote = await api.get<QuoteDetail>(`/comercial/quotes/${id}`)
    setQ(quote)
    setFields(await api.get<CustomerField[]>(`/comercial/customer-fields?customer_type=${quote.customer_type}`))
  }, [id])

  useEffect(() => {
    load().catch((e) => setError(errMsg(e)))
  }, [load])

  const act = async (fn: () => Promise<unknown>, ok: string) => {
    setBusy(true)
    setError('')
    setFlash('')
    try {
      await fn()
      setFlash(ok)
      await load()
    } catch (e) {
      setError(errMsg(e) + (e instanceof ApiError && e.issues.length > 1 ? ' ' + e.issues.slice(1).join(' ') : ''))
    } finally {
      setBusy(false)
    }
  }

  if (error && !q) return <Alert>{error}</Alert>
  if (!q) return <Loading />

  const open = q.status === 'rascunho' || q.status === 'enviado'
  const known = new Set(fields.map((f) => f.field_key))
  const extra = Object.entries(q.customer_data).filter(([k]) => !known.has(k))

  return (
    <>
      <PageHeader
        title={q.code}
        subtitle={<>{q.sale_type_name} · {q.customer_type === 'pj' ? 'PJ' : 'PF'} · vendedor(a) {q.seller_name} · <Badge status={q.status} /></>}
        actions={
          <>
            {settings?.pdf_enabled && (
              <button className="btn" disabled={busy} onClick={() => api.openPdf(q.id).catch((e) => setError(errMsg(e)))}>Abrir PDF</button>
            )}
            {q.can_edit && <Link className="btn" to={`/comercial/orcamentos/${q.id}/editar`}>Editar</Link>}
            {q.status === 'rascunho' && (
              <button className="btn" disabled={busy} onClick={() => act(() => api.post(`/comercial/quotes/${q.id}/status`, { status: 'enviado' }), 'Marcado como enviado.')}>
                Marcar como enviado
              </button>
            )}
            {open && <button className="btn btn-danger-ghost" disabled={busy} onClick={() => setLostOpen(true)}>Perdido</button>}
            {open && <button className="btn btn-success" disabled={busy} onClick={() => setConfirmApprove(true)}>Aprovar venda</button>}
          </>
        }
      />
      {flash && <Alert kind="success">{flash}</Alert>}
      {error && <Alert>{error}</Alert>}

      <div className="editor">
        <div className="editor-main">
          <section className="card">
            <h2>Cliente</h2>
            <dl className="kv two">
              {fields.map((f) =>
                q.customer_data[f.field_key] ? (
                  <span className="contents" key={f.id}>
                    <dt>{f.label}</dt>
                    <dd>{f.field_type === 'date' ? dateBR(q.customer_data[f.field_key]) : q.customer_data[f.field_key]}</dd>
                  </span>
                ) : null,
              )}
              {extra.map(([k, v]) => (
                <span className="contents" key={k}><dt>{k}</dt><dd>{v}</dd></span>
              ))}
            </dl>
            {Object.keys(q.customer_data).length === 0 && <p className="muted">Sem dados do cliente.</p>}
          </section>

          {q.lines.length > 0 && (
            <section className="card">
              <h2>Linhas</h2>
              <table className="table">
                <thead><tr><th>Número</th><th>Região</th><th>Situação</th><th>Reserva até</th></tr></thead>
                <tbody>
                  {q.lines.map((l) => (
                    <tr key={l.id}>
                      <td>{l.number}</td>
                      <td>{l.area}</td>
                      <td>
                        {l.quote_id === q.id ? <Badge status={l.status} /> : <span className="badge badge-perdido">Reserva expirou</span>}
                      </td>
                      <td>{l.quote_id === q.id && l.status === 'reservado' ? dateTimeBR(l.reserved_until) : '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              {open && q.lines.some((l) => l.quote_id !== q.id) && (
                <p className="muted small">Ao aprovar, linhas com reserva expirada são reservadas de novo se ainda estiverem livres.</p>
              )}
            </section>
          )}

          <section className="card">
            <h2>Histórico</h2>
            <dl className="kv two">
              <dt>Criado</dt><dd>{dateTimeBR(q.created_at)}</dd>
              <dt>Atualizado</dt><dd>{dateTimeBR(q.updated_at)}</dd>
              <dt>Enviado</dt><dd>{dateTimeBR(q.sent_at)}</dd>
              <dt>{q.status === 'perdido' ? 'Perdido em' : 'Aprovado em'}</dt><dd>{dateTimeBR(q.closed_at)}</dd>
              <dt>Validade da proposta</dt><dd>{dateBR(q.valid_until)}</dd>
              <dt>Ativação prevista</dt><dd>{dateBR(q.activation_date)}</dd>
              <dt>Vencimento</dt><dd>{q.due_day ? `Dia ${q.due_day}` : '—'}</dd>
              {q.lost_reason && <><dt>Motivo da perda</dt><dd>{q.lost_reason}</dd></>}
            </dl>
            {q.notes && <><h3>Observações</h3><p className="pre">{q.notes}</p></>}
          </section>

          {q.erp.length > 0 && (
            <section className="card">
              <h2>Integração MK</h2>
              {q.erp.map((e, i) => (
                <p key={i}>
                  <Badge status={e.status} /> {e.status === 'pendente' && 'Aguardando a integração com o MK ser ativada.'}
                  {e.external_ref && <> Código no MK: <strong>{e.external_ref}</strong></>}
                  {e.last_error && <span className="muted small"> · {e.last_error}</span>}
                </p>
              ))}
            </section>
          )}
        </div>
        <aside className="editor-side">
          <div className="card sticky">
            <h2>Valores</h2>
            <QuoteTotals calc={q.calc} />
            {q.status === 'rascunho' && (
              <button
                className="btn btn-ghost-danger btn-block"
                disabled={busy}
                onClick={() => {
                  if (confirm('Excluir este rascunho? As linhas reservadas voltam para o estoque.'))
                    api.del(`/comercial/quotes/${q.id}`).then(() => nav('/comercial/orcamentos')).catch((e) => setError(errMsg(e)))
                }}
              >
                Excluir rascunho
              </button>
            )}
          </div>
        </aside>
      </div>

      {confirmApprove && (
        <Modal
          title="Aprovar venda"
          onClose={() => setConfirmApprove(false)}
          footer={
            <>
              <button className="btn" onClick={() => setConfirmApprove(false)}>Cancelar</button>
              <button
                className="btn btn-success"
                disabled={busy}
                onClick={() => {
                  setConfirmApprove(false)
                  act(() => api.post(`/comercial/quotes/${q.id}/status`, { status: 'aprovado' }), 'Venda aprovada!')
                }}
              >
                Confirmar aprovação
              </button>
            </>
          }
        >
          <p>O orçamento será encerrado como <strong>{STATUS_LABEL.aprovado}</strong>: as linhas passam para vendidas e o pedido entra na fila de integração com o MK.</p>
          <p className="muted">Depois de aprovado, o orçamento não pode mais ser editado.</p>
        </Modal>
      )}

      {lostOpen && (
        <Modal
          title="Marcar como perdido"
          onClose={() => setLostOpen(false)}
          footer={
            <>
              <button className="btn" onClick={() => setLostOpen(false)}>Cancelar</button>
              <button
                className="btn btn-danger"
                disabled={!reason.trim() || busy}
                onClick={() => {
                  setLostOpen(false)
                  act(() => api.post(`/comercial/quotes/${q.id}/status`, { status: 'perdido', lost_reason: reason }), 'Orçamento marcado como perdido.')
                }}
              >
                Confirmar
              </button>
            </>
          }
        >
          <div className="chips">
            {LOST_REASONS.map((r) => (
              <button key={r} type="button" className={'chip chip-btn' + (reason === r ? ' on' : '')} onClick={() => setReason(r)}>{r}</button>
            ))}
          </div>
          <Field label="Motivo">
            <input value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Ou descreva o motivo" />
          </Field>
          <p className="muted small">As linhas reservadas voltam para o estoque.</p>
        </Modal>
      )}
    </>
  )
}
