import { useEffect, useMemo, useState } from 'react'
import { ExternalLink, Pencil, Plus, Search } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { useSession } from '../../session'

interface LinkItem {
  id: number
  title: string
  url: string
  description: string
  category: string
  can_edit: boolean
}

/** Endereços de sistemas, painéis e documentação do setor, por categoria. */
export default function Links() {
  const { readOnly } = useSession()
  const [list, setList] = useState<LinkItem[] | null>(null)
  const [error, setError] = useState('')
  const [q, setQ] = useState('')
  const [edit, setEdit] = useState<Partial<LinkItem> | null>(null)
  const load = () => api.get<LinkItem[]>('/links').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
  }, [])
  const groups = useMemo(() => {
    const n = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
    const m = new Map<string, LinkItem[]>()
    for (const l of list ?? []) {
      if (q && !n(`${l.title} ${l.description} ${l.url} ${l.category}`).includes(n(q))) continue
      const c = l.category || 'Outros'
      m.set(c, [...(m.get(c) ?? []), l])
    }
    return [...m.entries()]
  }, [list, q])
  const categories = [...new Set((list ?? []).map((l) => l.category).filter(Boolean))]
  return (
    <>
      <PageHeader title="Links úteis" actions={!readOnly('links') && <button className="btn btn-primary" onClick={() => setEdit({ category: '' })}><Plus size={16} /> Novo link</button>} />
      <div className="filters"><div className="search-input"><Search size={15} /><input placeholder="Buscar" value={q} onChange={(e) => setQ(e.target.value)} autoFocus /></div></div>
      <Alert>{error}</Alert>
      {!list ? <Loading /> : groups.length === 0 ? <Empty>{list.length ? 'Nada encontrado.' : 'Nenhum link cadastrado.'}</Empty> : groups.map(([cat, items]) => (
        <section key={cat} className="home-group">
          <h3>{cat}</h3>
          <div className="tile-grid">
            {items.map((l) => (
              <div key={l.id} className="tile link-tile">
                <a href={l.url} target="_blank" rel="noreferrer noopener">
                  <ExternalLink size={18} />
                  <span><strong>{l.title}</strong>{l.description && <span className="muted small">{l.description}</span>}</span>
                </a>
                {l.can_edit && !readOnly('links') && <button className="icon-btn" aria-label="Editar" onClick={() => setEdit(l)}><Pencil size={14} /></button>}
              </div>
            ))}
          </div>
        </section>
      ))}
      {edit && (
        <LinkForm l={edit} categories={categories} onClose={() => setEdit(null)} onSaved={() => { setEdit(null); load() }} />
      )}
    </>
  )
}

function LinkForm({ l, categories, onClose, onSaved }: { l: Partial<LinkItem>; categories: string[]; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState(l)
  const [error, setError] = useState('')
  return (
    <Modal title={l.id ? 'Editar link' : 'Novo link'} onClose={onClose}
      footer={
        <>
          {l.id && <button className="btn btn-danger-ghost" onClick={() => confirm('Excluir este link?') && api.del(`/links/${l.id}`).then(onSaved).catch((e) => setError(errMsg(e)))}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => (f.id ? api.put(`/links/${f.id}`, f) : api.post('/links', f)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.title ?? ''} autoFocus onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
      <Field label="Endereço"><input type="url" placeholder="https://" value={f.url ?? ''} onChange={(e) => setF({ ...f, url: e.target.value })} /></Field>
      <Field label="Categoria">
        <input list="link-cats" value={f.category ?? ''} onChange={(e) => setF({ ...f, category: e.target.value })} />
        <datalist id="link-cats">{categories.map((c) => <option key={c} value={c} />)}</datalist>
      </Field>
      <Field label="Descrição"><input value={f.description ?? ''} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
    </Modal>
  )
}
