import { useCallback, useEffect, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { CalendarClock, MessageSquare, Plus, Search, Trash2 } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import { dateTime } from '../../util'
import { isoToLocal, localToISO, PRIORITY, STATUS, useSectorPeople, type Task } from './shared'

function DueBadge({ t }: { t: Task }) {
  if (!t.due_at || t.status === 'concluida') return null
  const late = new Date(t.due_at).getTime() < Date.now()
  return (
    <Badge kind={late ? 'danger' : 'muted'}>
      <CalendarClock size={12} /> {late ? 'Atrasada · ' : ''}{dateTime(t.due_at)}
    </Badge>
  )
}

/** Tarefas do setor: lista com filtros e edição num painel. */
export default function Tarefas() {
  const { user, readOnly } = useSession()
  const nav = useNavigate()
  const { id } = useParams()
  const people = useSectorPeople()
  const [status, setStatus] = useState<'abertas' | 'concluidas' | 'todas'>('abertas')
  const [scope, setScope] = useState<'setor' | 'minhas'>(isAdmin(user) ? 'setor' : 'minhas')
  const [q, setQ] = useState('')
  const [list, setList] = useState<Task[] | null>(null)
  const [error, setError] = useState('')
  const [editing, setEditing] = useState<Partial<Task> | null>(null)
  const ro = readOnly('tarefas')

  const load = useCallback(() => {
    api.get<Task[]>(`/tarefas?status=${status}&escopo=${scope}&q=${encodeURIComponent(q)}`).then(setList).catch((e) => setError(errMsg(e)))
  }, [status, scope, q])
  useEffect(() => {
    const t = setTimeout(load, 200)
    return () => clearTimeout(t)
  }, [load])

  const quickStatus = async (t: Task, s: Task['status']) => {
    try {
      await api.post(`/tarefas/${t.id}/status`, { status: s })
      load()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  return (
    <>
      <PageHeader
        title="Tarefas"
        actions={!ro && <button className="btn btn-primary" onClick={() => setEditing({ priority: 'media', status: 'pendente', assignee_id: user?.id ?? null })}><Plus size={16} /> Nova tarefa</button>}
      />
      <div className="filters">
        <div className="segmented small">
          {(['abertas', 'concluidas', 'todas'] as const).map((s) => (
            <button key={s} className={status === s ? 'on' : ''} onClick={() => setStatus(s)}>{{ abertas: 'Abertas', concluidas: 'Concluídas', todas: 'Todas' }[s]}</button>
          ))}
        </div>
        {isAdmin(user) && (
          <div className="segmented small">
            <button className={scope === 'setor' ? 'on' : ''} onClick={() => setScope('setor')}>Do setor</button>
            <button className={scope === 'minhas' ? 'on' : ''} onClick={() => setScope('minhas')}>Minhas</button>
          </div>
        )}
        <div className="search-input"><Search size={15} /><input placeholder="Buscar tarefa" value={q} onChange={(e) => setQ(e.target.value)} /></div>
      </div>
      <Alert>{error}</Alert>
      {!list ? <Loading /> : list.length === 0 ? <Empty>{status === 'abertas' ? 'Nenhuma tarefa aberta. 🎉' : 'Nenhuma tarefa encontrada.'}</Empty> : (
        <div className="task-list">
          {list.map((t) => (
            <div key={t.id} className={'task-row' + (t.status === 'concluida' ? ' done' : '')}>
              <input
                type="checkbox"
                className="task-check"
                checked={t.status === 'concluida'}
                disabled={!t.can_edit || ro}
                title={t.status === 'concluida' ? 'Reabrir' : 'Concluir'}
                onChange={(e) => quickStatus(t, e.target.checked ? 'concluida' : 'pendente')}
              />
              <button className="task-main" onClick={() => nav(`/tarefas/${t.id}`)}>
                <strong>{t.title}</strong>
                <span className="task-meta">
                  <Badge kind={PRIORITY[t.priority][1]}>{PRIORITY[t.priority][0]}</Badge>
                  {t.status === 'em_andamento' && <Badge kind="info">Em andamento</Badge>}
                  <DueBadge t={t} />
                  {t.ticket_number && <Badge kind="muted">Ticket #{t.ticket_number}</Badge>}
                  <span className="muted small">{t.assignee_name ? `→ ${t.assignee_name}` : 'sem responsável'}</span>
                  {t.comments > 0 && <span className="muted small"><MessageSquare size={12} /> {t.comments}</span>}
                </span>
              </button>
            </div>
          ))}
        </div>
      )}
      {editing && (
        <TaskForm task={editing} people={people} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); load() }} />
      )}
      {id && <TaskDetail id={Number(id)} people={people} onClose={() => nav('/tarefas')} onChanged={load} />}
    </>
  )
}

function TaskForm({ task, people, onClose, onSaved }: { task: Partial<Task>; people: { id: number; name: string }[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ ...task, due_local: isoToLocal(task.due_at ?? null) })
  const [error, setError] = useState('')
  const save = async () => {
    const body = { title: f.title, description: f.description ?? '', priority: f.priority, status: f.status, due_at: localToISO(f.due_local), assignee_id: f.assignee_id || null }
    try {
      if (f.id) await api.put(`/tarefas/${f.id}`, body)
      else await api.post('/tarefas', body)
      onSaved()
    } catch (e) {
      setError(errMsg(e))
    }
  }
  return (
    <Modal
      wide
      title={f.id ? 'Editar tarefa' : 'Nova tarefa'}
      onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={save}>Salvar</button></>}
    >
      <Alert>{error}</Alert>
      <Field label="Título"><input value={f.title ?? ''} autoFocus onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
      <Field label="Descrição"><textarea rows={4} value={f.description ?? ''} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
      <div className="form-grid">
        <Field label="Responsável">
          <select value={f.assignee_id ?? ''} onChange={(e) => setF({ ...f, assignee_id: e.target.value ? Number(e.target.value) : null })}>
            <option value="">Ninguém</option>
            {people.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
          </select>
        </Field>
        <Field label="Prazo"><input type="datetime-local" value={f.due_local} onChange={(e) => setF({ ...f, due_local: e.target.value })} /></Field>
        <Field label="Prioridade">
          <div className="segmented full">
            {(['baixa', 'media', 'alta'] as const).map((p) => <button key={p} type="button" className={f.priority === p ? 'on' : ''} onClick={() => setF({ ...f, priority: p })}>{PRIORITY[p][0]}</button>)}
          </div>
        </Field>
        <Field label="Situação">
          <select value={f.status} onChange={(e) => setF({ ...f, status: e.target.value as Task['status'] })}>
            {(['pendente', 'em_andamento', 'concluida'] as const).map((s) => <option key={s} value={s}>{STATUS[s][0]}</option>)}
          </select>
        </Field>
      </div>
    </Modal>
  )
}

interface Comment {
  id: number
  user_id: number
  user_name: string
  body: string
  created_at: string
}

function TaskDetail({ id, people, onClose, onChanged }: { id: number; people: { id: number; name: string }[]; onClose: () => void; onChanged: () => void }) {
  const { user, readOnly } = useSession()
  const [d, setD] = useState<{ task: Task; comments: Comment[] } | null>(null)
  const [error, setError] = useState('')
  const [body, setBody] = useState('')
  const [edit, setEdit] = useState(false)
  const load = useCallback(() => {
    api.get<{ task: Task; comments: Comment[] }>(`/tarefas/${id}`).then(setD).catch((e) => setError(errMsg(e)))
  }, [id])
  useEffect(load, [load])
  if (edit && d) return <TaskForm task={d.task} people={people} onClose={() => setEdit(false)} onSaved={() => { setEdit(false); load(); onChanged() }} />
  const t = d?.task
  return (
    <Modal
      wide
      title={t ? t.title : 'Tarefa'}
      onClose={onClose}
      footer={
        t && (
          <>
            {(isAdmin(user) || t.created_by === user?.id) && !readOnly('tarefas') && (
              <button
                className="btn btn-danger-ghost"
                onClick={async () => {
                  if (!confirm('Excluir esta tarefa?')) return
                  try {
                    await api.del(`/tarefas/${t.id}`)
                    onChanged()
                    onClose()
                  } catch (e) {
                    setError(errMsg(e))
                  }
                }}
              >
                <Trash2 size={14} /> Excluir
              </button>
            )}
            <span className="spacer" />
            {t.can_edit && !readOnly('tarefas') && <button className="btn" onClick={() => setEdit(true)}>Editar</button>}
            <button className="btn btn-primary" onClick={onClose}>Fechar</button>
          </>
        )
      }
    >
      <Alert>{error}</Alert>
      {!t ? <Loading /> : (
        <>
          <div className="task-meta big">
            <Badge kind={STATUS[t.status][1]}>{STATUS[t.status][0]}</Badge>
            <Badge kind={PRIORITY[t.priority][1]}>Prioridade {PRIORITY[t.priority][0].toLowerCase()}</Badge>
            <DueBadge t={t} />
          </div>
          <dl className="kv">
            <dt>Responsável</dt><dd>{t.assignee_name || '—'}</dd>
            <dt>Criada por</dt><dd>{t.created_name} em {dateTime(t.created_at)}</dd>
            {t.completed_at && <><dt>Concluída em</dt><dd>{dateTime(t.completed_at)}</dd></>}
          </dl>
          {t.description && <p className="pre task-desc">{t.description}</p>}
          <h3>Comentários</h3>
          {d.comments.length === 0 && <p className="muted small">Nenhum comentário.</p>}
          <ul className="comments">
            {d.comments.map((c) => (
              <li key={c.id}>
                <div className="row-between">
                  <strong>{c.user_name}</strong>
                  <span className="muted small">
                    {dateTime(c.created_at)}{' '}
                    {(c.user_id === user?.id || isAdmin(user)) && (
                      <button className="link danger-text" onClick={() => api.del(`/tarefas/${t.id}/comentarios/${c.id}`).then(load)}>excluir</button>
                    )}
                  </span>
                </div>
                <p className="pre">{c.body}</p>
              </li>
            ))}
          </ul>
          {!readOnly('tarefas') && (
            <form
              className="comment-form"
              onSubmit={async (e) => {
                e.preventDefault()
                if (!body.trim()) return
                try {
                  await api.post(`/tarefas/${t.id}/comentarios`, { body })
                  setBody('')
                  load()
                  onChanged()
                } catch (err) {
                  setError(errMsg(err))
                }
              }}
            >
              <textarea rows={2} placeholder="Escreva um comentário" value={body} onChange={(e) => setBody(e.target.value)} />
              <button className="btn btn-primary" disabled={!body.trim()}>Comentar</button>
            </form>
          )}
        </>
      )}
    </Modal>
  )
}
