import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Badge, Field, Modal, PageHeader } from '../../components/ui'
import { dateTimeBR } from '../../format'
import type { PhoneLine } from '../../types'

export default function Lines() {
  const [list, setList] = useState<PhoneLine[]>([])
  const [status, setStatus] = useState('')
  const [q, setQ] = useState('')
  const [error, setError] = useState('')
  const [flash, setFlash] = useState('')
  const [adding, setAdding] = useState(false)
  const [bulk, setBulk] = useState({ numbers: '', area: '' })
  const [edit, setEdit] = useState<PhoneLine | null>(null)

  const load = () =>
    api.get<PhoneLine[]>(`/comercial/lines?${new URLSearchParams({ status, q })}`).then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    const t = setTimeout(load, 200)
    return () => clearTimeout(t)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [status, q])

  const run = async (fn: () => Promise<unknown>, ok: string) => {
    setError('')
    try {
      await fn()
      setFlash(ok)
      load()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  return (
    <>
      <PageHeader
        title="Linhas telefônicas"
        subtitle="Estoque de números. Uma linha fica reservada enquanto está num orçamento aberto e vira vendida ao aprovar."
        actions={<button className="btn btn-primary" onClick={() => setAdding(true)}>+ Cadastrar linhas</button>}
      />
      <div className="filters">
        <input placeholder="Buscar número ou região…" value={q} onChange={(e) => setQ(e.target.value)} />
        <select value={status} onChange={(e) => setStatus(e.target.value)}>
          <option value="">Todas</option>
          <option value="disponivel">Disponíveis</option>
          <option value="reservado">Reservadas</option>
          <option value="vendido">Vendidas</option>
          <option value="inativo">Inativas</option>
        </select>
        <span className="muted small">{list.length} linha(s){list.length === 500 ? ' (mostrando as primeiras 500)' : ''}</span>
      </div>
      {error && <Alert>{error}</Alert>}
      {flash && <Alert kind="success">{flash}</Alert>}
      <div className="card flush">
        <table className="table">
          <thead><tr><th>Número</th><th>Região</th><th>Situação</th><th>Orçamento</th><th>Reserva até</th><th /></tr></thead>
          <tbody>
            {list.map((l) => (
              <tr key={l.id}>
                <td><strong>{l.number}</strong>{l.notes && <div className="muted small">{l.notes}</div>}</td>
                <td>{l.area}</td>
                <td><Badge status={l.status} /></td>
                <td>{l.quote_id ? <Link to={`/comercial/orcamentos/${l.quote_id}`}>{l.quote_code}</Link> : '—'}{l.seller_name && <div className="muted small">{l.seller_name}</div>}</td>
                <td>{l.status === 'reservado' ? dateTimeBR(l.reserved_until) : '—'}</td>
                <td className="num actions-cell">
                  {l.status === 'reservado' && (
                    <button className="btn btn-sm" onClick={() => confirm('Liberar esta reserva? A linha some do orçamento na próxima edição.') && run(() => api.put(`/comercial/lines/${l.id}`, { ...l, status: 'disponivel' }), 'Reserva liberada.')}>
                      Liberar
                    </button>
                  )}
                  {l.status === 'disponivel' && <button className="btn btn-sm" onClick={() => run(() => api.put(`/comercial/lines/${l.id}`, { ...l, status: 'inativo' }), 'Linha inativada.')}>Inativar</button>}
                  {l.status === 'inativo' && <button className="btn btn-sm" onClick={() => run(() => api.put(`/comercial/lines/${l.id}`, { ...l, status: 'disponivel' }), 'Linha reativada.')}>Reativar</button>}
                  {l.status !== 'vendido' && <button className="btn btn-sm" onClick={() => setEdit({ ...l })}>Editar</button>}
                  {(l.status === 'disponivel' || l.status === 'inativo') && (
                    <button className="btn btn-sm btn-ghost-danger" onClick={() => confirm(`Excluir ${l.number}?`) && run(() => api.del(`/comercial/lines/${l.id}`), 'Linha excluída.')}>Excluir</button>
                  )}
                </td>
              </tr>
            ))}
            {list.length === 0 && <tr><td colSpan={6} className="muted">Nenhuma linha.</td></tr>}
          </tbody>
        </table>
      </div>

      {adding && (
        <Modal
          title="Cadastrar linhas"
          onClose={() => setAdding(false)}
          footer={
            <button
              className="btn btn-primary"
              disabled={!bulk.numbers.trim()}
              onClick={async () => {
                try {
                  const r = await api.post<{ created: number; skipped: string[] }>('/comercial/lines', bulk)
                  setFlash(`${r.created} linha(s) cadastrada(s).` + (r.skipped.length ? ` Já existiam: ${r.skipped.join(', ')}.` : ''))
                  setAdding(false)
                  setBulk({ numbers: '', area: '' })
                  load()
                } catch (e) {
                  setError(errMsg(e))
                }
              }}
            >
              Cadastrar
            </button>
          }
        >
          <Field label="Números" hint="Um por linha (ou separados por vírgula). Duplicados são ignorados.">
            <textarea rows={8} value={bulk.numbers} onChange={(e) => setBulk({ ...bulk, numbers: e.target.value })} placeholder={'(55) 3221-0001\n(55) 3221-0002'} />
          </Field>
          <Field label="Região / cidade (opcional)">
            <input value={bulk.area} onChange={(e) => setBulk({ ...bulk, area: e.target.value })} />
          </Field>
        </Modal>
      )}

      {edit && (
        <Modal
          title={`Editar ${edit.number}`}
          onClose={() => setEdit(null)}
          footer={<button className="btn btn-primary" onClick={() => run(() => api.put(`/comercial/lines/${edit.id}`, edit), 'Linha atualizada.').then(() => setEdit(null))}>Salvar</button>}
        >
          <Field label="Número"><input value={edit.number} onChange={(e) => setEdit({ ...edit, number: e.target.value })} /></Field>
          <Field label="Região"><input value={edit.area} onChange={(e) => setEdit({ ...edit, area: e.target.value })} /></Field>
          <Field label="Observações"><input value={edit.notes} onChange={(e) => setEdit({ ...edit, notes: e.target.value })} /></Field>
        </Modal>
      )}
    </>
  )
}
