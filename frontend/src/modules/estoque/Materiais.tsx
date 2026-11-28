import { useEffect, useMemo, useState } from 'react'
import { History, Plus, Search } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader, Toggle } from '../../components/ui'
import { useSession } from '../../session'
import { dateTime } from '../../util'
import { useTechnicians } from './shared'

interface Material {
  id: number
  name: string
  unit: string
  category: string
  min_stock: number
  active: boolean
  balance: number
}

type MoveType = 'ENTRADA' | 'SAIDA' | 'AJUSTE' | 'TRANSFERENCIA'

const MOVE_LABEL: Record<string, string> = {
  ENTRADA: 'Entrada',
  SAIDA: 'Saída',
  AJUSTE: 'Ajuste',
  TRANSFERENCIA_SAIDA: 'Enviado a outra cidade',
  TRANSFERENCIA_ENTRADA: 'Recebido de outra cidade',
}

/** Materiais sem serial (conectores, cabos, fibras...) com saldo por cidade. */
export default function Materiais() {
  const { cidade } = useSession()
  const [list, setList] = useState<Material[] | null>(null)
  const [error, setError] = useState('')
  const [q, setQ] = useState('')
  const [onlyLow, setOnlyLow] = useState(false)
  const [edit, setEdit] = useState<Material | null>(null)
  const [moving, setMoving] = useState<{ m: Material; type: MoveType } | null>(null)
  const [history, setHistory] = useState<Material | null>(null)

  const load = () => api.get<Material[]>('/estoque/materiais').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
  }, [cidade])

  const filtered = useMemo(() => {
    const n = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
    return (list ?? []).filter((m) => (!q || n(m.name + ' ' + m.category).includes(n(q))) && (!onlyLow || (m.min_stock > 0 && m.balance < m.min_stock)))
  }, [list, q, onlyLow])

  return (
    <>
      <PageHeader
        title="Materiais"
        subtitle="Itens sem serial, com saldo separado por cidade. O saldo nunca fica negativo."
        actions={<button className="btn btn-primary" onClick={() => setEdit({ id: 0, name: '', unit: 'un', category: 'Geral', min_stock: 0, active: true, balance: 0 })}><Plus size={16} /> Novo material</button>}
      />
      <Alert>{error}</Alert>
      <div className="filters">
        <div className="search-input"><Search size={15} /><input placeholder="Buscar material" value={q} onChange={(e) => setQ(e.target.value)} /></div>
        <Toggle checked={onlyLow} onChange={setOnlyLow} label="Só abaixo do mínimo" />
      </div>
      {!list ? <Loading /> : filtered.length === 0 ? <Empty>{list.length ? 'Nenhum material com esse filtro.' : 'Nenhum material cadastrado.'}</Empty> : (
        <div className="card flush">
          <table className="table">
            <thead><tr><th>Material</th><th>Categoria</th><th className="num">Saldo</th><th className="num">Mínimo</th><th /></tr></thead>
            <tbody>
              {filtered.map((m) => {
                const low = m.min_stock > 0 && m.balance < m.min_stock
                return (
                  <tr key={m.id} className={m.active ? '' : 'inactive'}>
                    <td><button className="link strong" onClick={() => setEdit(m)}>{m.name}</button></td>
                    <td>{m.category}</td>
                    <td className="num"><strong>{m.balance}</strong> {m.unit} {low && <Badge kind="danger">abaixo do mínimo</Badge>}</td>
                    <td className="num">{m.min_stock || '—'}</td>
                    <td className="num actions-cell">
                      <button className="btn btn-sm" onClick={() => setMoving({ m, type: 'ENTRADA' })}>Entrada</button>
                      <button className="btn btn-sm" onClick={() => setMoving({ m, type: 'SAIDA' })} disabled={m.balance === 0}>Saída</button>
                      <button className="btn btn-sm" onClick={() => setMoving({ m, type: 'TRANSFERENCIA' })} disabled={m.balance === 0}>Enviar</button>
                      <button className="btn btn-sm" onClick={() => setMoving({ m, type: 'AJUSTE' })}>Contagem</button>
                      <button className="icon-btn" title="Histórico" aria-label="Histórico" onClick={() => setHistory(m)}><History size={16} /></button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
      {edit && <EditMaterial m={edit} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load() }} />}
      {moving && <MoveMaterial m={moving.m} type={moving.type} onClose={() => setMoving(null)} onSaved={() => { setMoving(null); load() }} />}
      {history && <MaterialHistory m={history} onClose={() => setHistory(null)} />}
    </>
  )
}

function EditMaterial({ m, onClose, onSaved }: { m: Material; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState(m)
  const [error, setError] = useState('')
  return (
    <Modal
      title={m.id ? 'Editar material' : 'Novo material'}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => (f.id ? api.put(`/estoque/materiais/${f.id}`, f) : api.post('/estoque/materiais', f)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button>
        </>
      }
    >
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.name} autoFocus onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <div className="form-grid three">
        <Field label="Unidade"><input value={f.unit} onChange={(e) => setF({ ...f, unit: e.target.value })} placeholder="un, m, cx" /></Field>
        <Field label="Categoria"><input value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} /></Field>
        <Field label="Estoque mínimo" hint="Avisa quando o saldo da cidade ficar abaixo."><input type="number" min={0} value={f.min_stock} onChange={(e) => setF({ ...f, min_stock: Number(e.target.value) })} /></Field>
      </div>
      {f.id > 0 && <Toggle checked={f.active} onChange={(v) => setF({ ...f, active: v })} label={f.active ? 'Ativo' : 'Inativo'} />}
    </Modal>
  )
}

function MoveMaterial({ m, type, onClose, onSaved }: { m: Material; type: MoveType; onClose: () => void; onSaved: () => void }) {
  const { ctx, cidade } = useSession()
  const { technicians } = useTechnicians(cidade)
  const [qty, setQty] = useState(type === 'AJUSTE' ? m.balance : 1)
  const [tech, setTech] = useState(0)
  const [to, setTo] = useState(0)
  const [reason, setReason] = useState('')
  const [error, setError] = useState('')
  const title = { ENTRADA: 'Entrada', SAIDA: 'Saída', AJUSTE: 'Contagem (ajuste)', TRANSFERENCIA: 'Enviar para outra cidade' }[type]
  const result = type === 'ENTRADA' ? m.balance + qty : type === 'AJUSTE' ? qty : m.balance - qty
  return (
    <Modal
      title={`${title}: ${m.name}`}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button
            className="btn btn-primary"
            disabled={result < 0 || (type === 'TRANSFERENCIA' && !to) || (type === 'AJUSTE' && !reason.trim())}
            onClick={() =>
              api.post(`/estoque/materiais/${m.id}/movimentos`, { type, quantity: qty, technician_id: tech || null, to_city_id: to, reason })
                .then(onSaved).catch((e) => setError(errMsg(e)))
            }
          >
            Registrar
          </button>
        </>
      }
    >
      <Alert>{error}</Alert>
      <Field label={type === 'AJUSTE' ? 'Quantidade contada' : 'Quantidade'} hint={`Saldo atual: ${m.balance} ${m.unit}. Depois: ${result} ${m.unit}.`}>
        <input type="number" min={0} value={qty} autoFocus onChange={(e) => setQty(Math.max(0, Number(e.target.value)))} />
      </Field>
      {result < 0 && <Alert>Saldo insuficiente.</Alert>}
      {type === 'SAIDA' && (
        <Field label="Para o técnico (opcional)">
          <select value={tech} onChange={(e) => setTech(Number(e.target.value))}>
            <option value={0}>—</option>
            {technicians.filter((t) => t.active).map((t) => <option key={t.id} value={t.id}>{t.name}</option>)}
          </select>
        </Field>
      )}
      {type === 'TRANSFERENCIA' && (
        <Field label="Cidade de destino">
          <select value={to} onChange={(e) => setTo(Number(e.target.value))}>
            <option value={0}>Escolha…</option>
            {ctx?.cidades.filter((c) => c.id !== cidade).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
          </select>
        </Field>
      )}
      <Field label={type === 'AJUSTE' ? 'Motivo (obrigatório)' : 'Observação'}>
        <input value={reason} onChange={(e) => setReason(e.target.value)} />
      </Field>
    </Modal>
  )
}

function MaterialHistory({ m, onClose }: { m: Material; onClose: () => void }) {
  const [list, setList] = useState<{ id: number; type: string; quantity: number; balance: number; technician: string; reason: string; actor: string; created_at: string }[] | null>(null)
  useEffect(() => {
    api.get<typeof list>(`/estoque/materiais/${m.id}/movimentos`).then(setList).catch(() => setList([]))
  }, [m.id])
  return (
    <Modal wide title={`Histórico: ${m.name}`} onClose={onClose}>
      {!list ? <Loading /> : list.length === 0 ? <Empty>Sem movimentos nesta cidade.</Empty> : (
        <table className="table">
          <thead><tr><th>Quando</th><th>Movimento</th><th className="num">Qtd.</th><th className="num">Saldo</th><th>Detalhe</th></tr></thead>
          <tbody>
            {list.map((x) => (
              <tr key={x.id}>
                <td>{dateTime(x.created_at)}</td>
                <td>{MOVE_LABEL[x.type] ?? x.type}</td>
                <td className="num">{x.quantity > 0 ? '+' : ''}{x.quantity}</td>
                <td className="num">{x.balance}</td>
                <td className="small">{[x.technician && `para ${x.technician}`, x.reason, `por ${x.actor}`].filter(Boolean).join(' · ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Modal>
  )
}
