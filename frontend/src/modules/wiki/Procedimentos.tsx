import { useCallback, useEffect, useState } from 'react'
import { Plus } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader, Toggle } from '../../components/ui'
import { Markdown } from '../../components/Markdown'
import { dateTime } from '../../util'

interface Proc { id: number; title: string; category: string; body?: string; active: boolean; updated_by: string; updated_at: string }
interface Rev { id: number; title: string; note: string; by: string; created_at: string }

/** Procedimentos que o tira-dúvidas usa para responder. */
export default function Procedimentos() {
  const [list, setList] = useState<Proc[] | null>(null)
  const [edit, setEdit] = useState<Partial<Proc> | null>(null)
  const [revs, setRevs] = useState<Rev[]>([])
  const [error, setError] = useState('')
  const load = useCallback(() => api.get<Proc[]>('/procedimentos').then(setList).catch((e) => setError(errMsg(e))), [])
  useEffect(() => {
    load()
  }, [load])
  const open = (p: Proc) => api.get<{ procedure: Proc; revisions: Rev[] }>(`/procedimentos/${p.id}`).then((d) => { setEdit(d.procedure); setRevs(d.revisions) })
  return (
    <>
      <PageHeader title="Tira-dúvidas: procedimentos"
        subtitle="O tira-dúvidas da tela de acesso responde só com estes textos (e com as páginas da wiki marcadas para isso). Uma seção “## Contato” aparece à parte na resposta."
        actions={<button className="btn btn-primary" onClick={() => { setRevs([]); setEdit({ title: '', category: '', body: '', active: true }) }}><Plus size={16} /> Novo procedimento</button>} />
      <Alert>{error}</Alert>
      {!list ? <Loading /> : list.length === 0 ? <Empty>Nenhum procedimento. Escreva um passo a passo para cada dúvida comum.</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>Procedimento</th><th>Categoria</th><th>Atualizado</th></tr></thead>
            <tbody>
              {list.map((p) => (
                <tr key={p.id} className={p.active ? '' : 'inactive'} onClick={() => open(p)}>
                  <td><strong>{p.title}</strong> {!p.active && <Badge kind="muted">inativo</Badge>}</td>
                  <td>{p.category || '—'}</td>
                  <td className="small">{dateTime(p.updated_at)} · {p.updated_by}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {edit && <ProcForm p={edit} revs={revs} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load() }} />}
    </>
  )
}

function ProcForm({ p, revs, onClose, onSaved }: { p: Partial<Proc>; revs: Rev[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ title: p.title ?? '', category: p.category ?? '', body: p.body ?? '', active: p.active ?? true, note: '' })
  const [preview, setPreview] = useState(false)
  const [error, setError] = useState('')
  return (
    <Modal wide title={p.id ? 'Editar procedimento' : 'Novo procedimento'} onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={() => (p.id ? api.put(`/procedimentos/${p.id}`, f) : api.post('/procedimentos', f)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button></>}>
      <Alert>{error}</Alert>
      <div className="form-grid">
        <Field label="Título"><input value={f.title} autoFocus onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
        <Field label="Categoria"><input value={f.category} onChange={(e) => setF({ ...f, category: e.target.value })} /></Field>
      </div>
      <div className="segmented small"><button className={!preview ? 'on' : ''} onClick={() => setPreview(false)}>Escrever</button><button className={preview ? 'on' : ''} onClick={() => setPreview(true)}>Prévia</button></div>
      {preview ? <div className="card md-preview"><Markdown text={f.body} /></div> : <textarea className="mono md-editor" rows={14} value={f.body} onChange={(e) => setF({ ...f, body: e.target.value })} />}
      <div className="form-grid">
        <Field label="Nota da alteração (opcional)"><input value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} /></Field>
        <div className="field"><span className="field-label">Situação</span><Toggle checked={f.active} onChange={(v) => setF({ ...f, active: v })} label={f.active ? 'Usado pelo tira-dúvidas' : 'Inativo'} /></div>
      </div>
      {revs.length > 0 && (
        <>
          <h3>Revisões</h3>
          <ul className="plain-list">
            {revs.map((r) => (
              <li key={r.id}>
                <span className="small">{dateTime(r.created_at)} · {r.by}{r.note ? ` · ${r.note}` : ''}</span>
                <button className="link small" onClick={() => confirm('Voltar o procedimento a esta revisão?') && api.post(`/procedimentos/revisoes/${r.id}/restaurar`).then(onSaved)}>restaurar</button>
              </li>
            ))}
          </ul>
        </>
      )}
    </Modal>
  )
}
