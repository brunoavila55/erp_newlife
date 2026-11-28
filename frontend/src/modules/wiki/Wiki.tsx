import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { ChevronDown, ChevronRight, FilePlus, History, Search } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, Toggle } from '../../components/ui'
import { Markdown } from '../../components/Markdown'
import { isAdmin, useSession } from '../../session'
import { dateTime } from '../../util'

interface Page {
  id: number
  sector_id: number
  sector: string
  parent_id: number | null
  title: string
  body?: string
  shared_llm: boolean
  position: number
  updated_by: string
  updated_at: string
}

/** Wiki do setor: árvore de páginas em Markdown. */
export default function Wiki() {
  const { id } = useParams()
  const nav = useNavigate()
  const { user, readOnly } = useSession()
  const [pages, setPages] = useState<Page[] | null>(null)
  const [q, setQ] = useState('')
  const [page, setPage] = useState<Page | null>(null)
  const [edit, setEdit] = useState<Partial<Page> | null>(null)
  const [revs, setRevs] = useState(false)
  const [open, setOpen] = useState<Set<number>>(new Set())
  const [error, setError] = useState('')
  const ro = readOnly('wiki')

  const load = useCallback(() => {
    api.get<Page[]>('/wiki?q=' + encodeURIComponent(q)).then(setPages).catch((e) => setError(errMsg(e)))
  }, [q])
  useEffect(() => {
    const t = setTimeout(load, 200)
    return () => clearTimeout(t)
  }, [load])
  useEffect(() => {
    if (!id) {
      setPage(null)
      return
    }
    api.get<Page>(`/wiki/${id}`).then((p) => {
      setPage(p)
      // Abre os ramos até a página.
      setOpen((o) => {
        const n = new Set(o)
        let cur = p.parent_id
        while (cur) {
          n.add(cur)
          cur = pages?.find((x) => x.id === cur)?.parent_id ?? null
        }
        return n
      })
    }).catch((e) => setError(errMsg(e)))
  }, [id, pages])

  const children = useMemo(() => {
    const m = new Map<number | null, Page[]>()
    for (const p of pages ?? []) {
      const key = q ? null : p.parent_id
      m.set(key, [...(m.get(key) ?? []), p])
    }
    return m
  }, [pages, q])

  const Tree = ({ parent, depth }: { parent: number | null; depth: number }) => (
    <ul className="wiki-tree" style={{ paddingLeft: depth ? 12 : 0 }}>
      {(children.get(parent) ?? []).map((p) => {
        const kids = !q && (children.get(p.id)?.length ?? 0) > 0
        const isOpen = open.has(p.id)
        return (
          <li key={p.id}>
            <div className={'wiki-node' + (String(p.id) === id ? ' on' : '')}>
              {kids ? (
                <button className="icon-btn" aria-label={isOpen ? 'Recolher' : 'Abrir'} onClick={() => { const n = new Set(open); if (isOpen) n.delete(p.id); else n.add(p.id); setOpen(n) }}>
                  {isOpen ? <ChevronDown size={14} /> : <ChevronRight size={14} />}
                </button>
              ) : <span className="wiki-spacer" />}
              <button className="link" onClick={() => nav(`/wiki/${p.id}`)}>{p.title}</button>
            </div>
            {kids && isOpen && <Tree parent={p.id} depth={depth + 1} />}
          </li>
        )
      })}
    </ul>
  )

  return (
    <div className="wiki">
      <aside className="wiki-side card">
        <div className="search-input"><Search size={14} /><input placeholder="Buscar nas páginas" value={q} onChange={(e) => setQ(e.target.value)} /></div>
        {!ro && <button className="btn btn-sm btn-primary" onClick={() => setEdit({ title: '', body: '', parent_id: null })}><FilePlus size={14} /> Nova página</button>}
        {!pages ? <Loading /> : pages.length === 0 ? <p className="muted small">{q ? 'Nada encontrado.' : 'Nenhuma página ainda.'}</p> : <Tree parent={null} depth={0} />}
      </aside>
      <section className="wiki-main">
        <Alert>{error}</Alert>
        {!page ? (
          <Empty>Escolha uma página à esquerda{!ro ? ' ou crie uma nova' : ''}.</Empty>
        ) : (
          <article className="card">
            <div className="row-between">
              <h1>{page.title}</h1>
              <span className="actions">
                {page.shared_llm && <Badge kind="info">No tira-dúvidas</Badge>}
                <button className="icon-btn" title="Revisões" aria-label="Revisões" onClick={() => setRevs(true)}><History size={16} /></button>
                {!ro && <button className="btn btn-sm" onClick={() => setEdit(page)}>Editar</button>}
                {!ro && <button className="btn btn-sm" onClick={() => setEdit({ title: '', body: '', parent_id: page.id })}>+ Subpágina</button>}
              </span>
            </div>
            <p className="muted small">{page.sector} · atualizada por {page.updated_by} em {dateTime(page.updated_at)}</p>
            <Markdown text={page.body ?? ''} />
            {isAdmin(user) && (
              <Toggle checked={page.shared_llm} onChange={(v) => api.post(`/wiki/${page.id}/llm`, { shared: v }).then(() => setPage({ ...page, shared_llm: v }))}
                label="Usar esta página no tira-dúvidas (a resposta fica visível sem login)" />
            )}
          </article>
        )}
      </section>
      {edit && (
        <PageForm page={edit} pages={pages ?? []} onClose={() => setEdit(null)} onSaved={(nid) => { setEdit(null); load(); nav(`/wiki/${nid}`) }}
          onDeleted={() => { setEdit(null); load(); nav('/wiki') }} />
      )}
      {revs && page && <Revisions id={page.id} onClose={() => setRevs(false)} />}
    </div>
  )
}

function PageForm({ page, pages, onClose, onSaved, onDeleted }: { page: Partial<Page>; pages: Page[]; onClose: () => void; onSaved: (id: number) => void; onDeleted: () => void }) {
  const [f, setF] = useState({ title: page.title ?? '', body: page.body ?? '', parent_id: page.parent_id ?? null as number | null })
  const [preview, setPreview] = useState(false)
  const [error, setError] = useState('')
  const save = () => (page.id ? api.put<{ id: number }>(`/wiki/${page.id}`, f) : api.post<{ id: number }>('/wiki', f)).then((r) => onSaved(r.id)).catch((e) => setError(errMsg(e)))
  return (
    <Modal wide title={page.id ? 'Editar página' : 'Nova página'} onClose={onClose}
      footer={
        <>
          {page.id && <button className="btn btn-danger-ghost" onClick={() => confirm('Excluir esta página?') && api.del(`/wiki/${page.id}`).then(onDeleted).catch((e) => setError(errMsg(e)))}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={save}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <div className="form-grid">
        <Field label="Título"><input value={f.title} autoFocus onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
        <Field label="Dentro de">
          <select value={f.parent_id ?? ''} onChange={(e) => setF({ ...f, parent_id: e.target.value ? Number(e.target.value) : null })}>
            <option value="">— raiz —</option>
            {pages.filter((p) => p.id !== page.id).map((p) => <option key={p.id} value={p.id}>{p.title}</option>)}
          </select>
        </Field>
      </div>
      <div className="segmented small"><button className={!preview ? 'on' : ''} onClick={() => setPreview(false)}>Escrever</button><button className={preview ? 'on' : ''} onClick={() => setPreview(true)}>Prévia</button></div>
      {preview ? <div className="card md-preview"><Markdown text={f.body || '_vazio_'} /></div> : (
        <textarea className="mono md-editor" rows={18} value={f.body} onChange={(e) => setF({ ...f, body: e.target.value })} placeholder="Markdown: # título, **negrito**, - lista, [link](https://...)" />
      )}
    </Modal>
  )
}

function Revisions({ id, onClose }: { id: number; onClose: () => void }) {
  const [list, setList] = useState<{ id: number; title: string; body: string; by: string; created_at: string }[] | null>(null)
  const [sel, setSel] = useState<number | null>(null)
  useEffect(() => {
    api.get<typeof list>(`/wiki/${id}/revisoes`).then((l) => { setList(l); setSel(l?.[0]?.id ?? null) }).catch(() => setList([]))
  }, [id])
  const cur = list?.find((r) => r.id === sel)
  return (
    <Modal wide title="Revisões" onClose={onClose}>
      {!list ? <Loading /> : (
        <div className="revisions">
          <ul className="plain-list">{list.map((r) => <li key={r.id}><button className={'link' + (r.id === sel ? ' strong' : '')} onClick={() => setSel(r.id)}>{dateTime(r.created_at)} · {r.by}</button></li>)}</ul>
          {cur && <div className="card md-preview"><h2>{cur.title}</h2><Markdown text={cur.body} /></div>}
        </div>
      )}
    </Modal>
  )
}
