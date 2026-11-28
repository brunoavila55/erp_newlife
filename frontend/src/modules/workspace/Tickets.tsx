import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { useSession } from '../../session'
import { dateTime } from '../../util'
import { PRIORITY, type Ticket } from './shared'

const KIND: Record<Ticket['kind'], string> = { problema: 'Pedido', plano: 'Criação de plano', monitor: 'Queda de equipamento' }

/** Pedidos recebidos pelo setor. Resgatar vira uma tarefa sua. */
export default function Tickets() {
  const { readOnly, can } = useSession()
  const nav = useNavigate()
  const [status, setStatus] = useState<'aberto' | 'resgatado' | 'descartado' | 'todos'>('aberto')
  const [list, setList] = useState<Ticket[] | null>(null)
  const [error, setError] = useState('')
  const [open, setOpen] = useState<Ticket | null>(null)
  const [discard, setDiscard] = useState<Ticket | null>(null)
  const load = useCallback(() => {
    api.get<Ticket[]>('/tickets?status=' + status).then(setList).catch((e) => setError(errMsg(e)))
  }, [status])
  useEffect(() => {
    load()
    const t = setInterval(load, 30000)
    return () => clearInterval(t)
  }, [load])
  const ro = readOnly('tickets')
  const canRescue = can('tarefas') && !readOnly('tarefas') && !ro

  const rescue = async (t: Ticket) => {
    try {
      const r = await api.post<{ task_id: number }>(`/tickets/${t.id}/resgatar`)
      nav(`/tarefas/${r.task_id}`)
    } catch (e) {
      setError(errMsg(e))
      load()
    }
  }

  return (
    <>
      <PageHeader title="Tickets" subtitle="Pedidos abertos pela tela de acesso (sem login) e pelo monitor. Ao resgatar, o ticket vira uma tarefa sua." />
      <div className="segmented tabs">
        {(['aberto', 'resgatado', 'descartado', 'todos'] as const).map((s) => (
          <button key={s} className={status === s ? 'on' : ''} onClick={() => setStatus(s)}>{{ aberto: 'Aguardando', resgatado: 'Resgatados', descartado: 'Descartados', todos: 'Todos' }[s]}</button>
        ))}
      </div>
      <Alert>{error}</Alert>
      {!list ? <Loading /> : list.length === 0 ? <Empty>{status === 'aberto' ? 'Nenhum ticket aguardando.' : 'Nenhum ticket aqui.'}</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>#</th><th>Assunto</th><th>Quem pediu</th><th>Prioridade</th><th>Aberto em</th><th /></tr></thead>
            <tbody>
              {list.map((t) => (
                <tr key={t.id} onClick={() => setOpen(t)}>
                  <td className="muted">{t.number}</td>
                  <td><strong>{t.title}</strong><div className="muted small">{KIND[t.kind]}</div></td>
                  <td>{t.requester_name}</td>
                  <td><Badge kind={PRIORITY[t.priority][1]}>{PRIORITY[t.priority][0]}</Badge></td>
                  <td>{dateTime(t.created_at)}</td>
                  <td className="num" onClick={(e) => e.stopPropagation()}>
                    {t.status === 'aberto' && canRescue && <button className="btn btn-sm btn-primary" onClick={() => rescue(t)}>Resgatar</button>}
                    {t.status === 'resgatado' && <span className="muted small">com {t.handled_by}</span>}
                    {t.status === 'descartado' && <Badge kind="muted">Descartado</Badge>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {open && (
        <Modal
          wide
          title={`Ticket #${open.number}: ${open.title}`}
          onClose={() => setOpen(null)}
          footer={
            <>
              {open.status === 'aberto' && !ro && <button className="btn btn-danger-ghost" onClick={() => { setDiscard(open); setOpen(null) }}>Descartar</button>}
              <span className="spacer" />
              {open.task_id && <button className="btn" onClick={() => nav(`/tarefas/${open.task_id}`)}>Ver tarefa</button>}
              {open.status === 'aberto' && canRescue && <button className="btn btn-primary" onClick={() => rescue(open)}>Resgatar</button>}
            </>
          }
        >
          <dl className="kv">
            <dt>Tipo</dt><dd>{KIND[open.kind]}</dd>
            <dt>Quem pediu</dt><dd>{open.requester_name}</dd>
            <dt>Aberto em</dt><dd>{dateTime(open.created_at)}</dd>
            {open.handled_by && <><dt>{open.status === 'descartado' ? 'Descartado por' : 'Resgatado por'}</dt><dd>{open.handled_by} em {dateTime(open.handled_at!)}</dd></>}
            {open.discard_reason && <><dt>Motivo</dt><dd>{open.discard_reason}</dd></>}
          </dl>
          <p className="pre task-desc">{open.description}</p>
          {!canRescue && open.status === 'aberto' && <p className="muted small">Para resgatar, o módulo Tarefas precisa estar liberado para escrita no seu setor.</p>}
        </Modal>
      )}
      {discard && <DiscardModal t={discard} onClose={() => setDiscard(null)} onDone={() => { setDiscard(null); load() }} />}
    </>
  )
}

function DiscardModal({ t, onClose, onDone }: { t: Ticket; onClose: () => void; onDone: () => void }) {
  const [reason, setReason] = useState('')
  const [error, setError] = useState('')
  return (
    <Modal
      title={`Descartar ticket #${t.number}`}
      onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-danger" disabled={!reason.trim()} onClick={() => api.post(`/tickets/${t.id}/descartar`, { reason }).then(onDone).catch((e) => setError(errMsg(e)))}>Descartar</button></>}
    >
      <Alert>{error}</Alert>
      <Field label="Motivo"><textarea rows={3} value={reason} autoFocus onChange={(e) => setReason(e.target.value)} placeholder="Ex.: pedido duplicado, já resolvido por telefone" /></Field>
    </Modal>
  )
}
