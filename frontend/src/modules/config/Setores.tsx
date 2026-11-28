import { useEffect, useState } from 'react'
import { Plus } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Field, Loading, Modal, PageHeader, Toggle } from '../../components/ui'
import { useSession } from '../../session'
import type { ModuleConfig, ModuleDef, Sector } from '../../types'

interface Catalogo {
  categorias: { key: string; nome: string }[]
  modulos: ModuleDef[]
}

export default function Setores() {
  const { reload } = useSession()
  const [list, setList] = useState<Sector[] | null>(null)
  const [cat, setCat] = useState<Catalogo | null>(null)
  const [error, setError] = useState('')
  const [edit, setEdit] = useState<Sector | null>(null)
  const [busy, setBusy] = useState(false)
  const [formError, setFormError] = useState('')

  const load = () => api.get<Sector[]>('/setores').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
    api.get<Catalogo>('/modulos').then(setCat).catch((e) => setError(errMsg(e)))
  }, [])

  if (!list || !cat) return error ? <Alert>{error}</Alert> : <Loading />
  const defaults = (): ModuleConfig[] => cat.modulos.map((m) => ({ key: m.key, enabled: true, read_only: false, data_scope: m.escopos[0] }))

  const save = async () => {
    if (!edit) return
    setBusy(true)
    setFormError('')
    try {
      const body = { name: edit.name, accepts_tickets: edit.accepts_tickets, receives_plans: !!edit.receives_plans, modules: edit.modules }
      if (edit.id) await api.put(`/setores/${edit.id}`, body)
      else await api.post('/setores', body)
      setEdit(null)
      load()
      reload()
    } catch (e) {
      setFormError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }
  const remove = async () => {
    if (!edit?.id || !confirm(`Excluir o setor ${edit.name}?`)) return
    try {
      await api.del(`/setores/${edit.id}`)
      setEdit(null)
      load()
      reload()
    } catch (e) {
      setFormError(errMsg(e))
    }
  }
  const patchModule = (key: string, p: Partial<ModuleConfig>) =>
    edit && setEdit({ ...edit, modules: edit.modules.map((m) => (m.key === key ? { ...m, ...p } : m)) })

  return (
    <>
      <PageHeader
        title="Setores e módulos"
        subtitle="Cada pessoa pertence a um setor e só vê os módulos ligados para ele. Módulos ainda em construção aparecem marcados."
        actions={
          <button className="btn btn-primary" onClick={() => setEdit({ id: 0, name: '', accepts_tickets: false, receives_plans: false, people: 0, modules: defaults() })}>
            <Plus size={16} /> Novo setor
          </button>
        }
      />
      <Alert>{error}</Alert>
      <div className="card flush">
        <table className="table clickable">
          <thead>
            <tr><th>Setor</th><th>Pessoas</th><th>Módulos ligados</th><th>Recebe tickets</th><th>Planos</th></tr>
          </thead>
          <tbody>
            {list.map((s) => {
              const on = s.modules.filter((m) => m.enabled && cat.modulos.find((d) => d.key === m.key)?.pronto)
              return (
                <tr key={s.id} onClick={() => { setFormError(''); setEdit(s) }}>
                  <td><strong>{s.name}</strong></td>
                  <td>{s.people}</td>
                  <td className="muted">{on.map((m) => cat.modulos.find((d) => d.key === m.key)?.nome).join(', ')}</td>
                  <td>{s.accepts_tickets ? 'Sim' : 'Não'}</td>
                  <td>{s.receives_plans ? 'Sim' : ''}</td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>

      {edit && (
        <Modal
          wide
          title={edit.id ? `Setor ${edit.name}` : 'Novo setor'}
          onClose={() => setEdit(null)}
          footer={
            <>
              {edit.id > 0 && <button className="btn btn-danger-ghost" onClick={remove}>Excluir</button>}
              <span className="spacer" />
              <button className="btn" onClick={() => setEdit(null)}>Cancelar</button>
              <button className="btn btn-primary" onClick={save} disabled={busy}>{busy ? 'Salvando…' : 'Salvar'}</button>
            </>
          }
        >
          <Alert>{formError}</Alert>
          <div className="form-grid">
            <Field label="Nome do setor">
              <input value={edit.name} autoFocus onChange={(e) => setEdit({ ...edit, name: e.target.value })} />
            </Field>
            <div className="field">
              <span className="field-label">Tickets</span>
              <Toggle checked={edit.accepts_tickets} onChange={(v) => setEdit({ ...edit, accepts_tickets: v })} label="Recebe pedidos (aparece na escolha ao abrir ticket)" />
              <Toggle checked={!!edit.receives_plans} onChange={(v) => setEdit({ ...edit, receives_plans: v })} label="Recebe os pedidos de criação de plano (só um setor)" />
            </div>
          </div>
          {cat.categorias.map((c) => {
            const mods = cat.modulos.filter((m) => m.categoria === c.key)
            if (mods.length === 0) return null
            return (
              <div key={c.key} className="module-group">
                <h3>{c.nome}</h3>
                {mods.map((d) => {
                  const m = edit.modules.find((x) => x.key === d.key) ?? { key: d.key, enabled: true, read_only: false, data_scope: d.escopos[0] }
                  return (
                    <div key={d.key} className={'module-row' + (d.pronto ? '' : ' pending')}>
                      <div className="module-info">
                        <strong>{d.nome}</strong> {!d.pronto && <Badge kind="muted">Em construção</Badge>}
                        {d.papel !== 'usuario' && <Badge kind="info">Só {d.papel === 'admin' ? 'admin' : 'superadmin'}</Badge>}
                        <div className="muted small">{d.descricao}</div>
                      </div>
                      <div className="module-controls">
                        <Toggle checked={d.fixo || m.enabled} disabled={d.fixo} onChange={(v) => patchModule(d.key, { enabled: v })} label={d.fixo ? 'Sempre ligado' : m.enabled ? 'Ligado' : 'Desligado'} />
                        {!d.fixo && m.enabled && (
                          <label className="check small">
                            <input type="checkbox" checked={m.read_only} onChange={(e) => patchModule(d.key, { read_only: e.target.checked })} />
                            Somente leitura
                          </label>
                        )}
                        {d.escopos.length > 1 && m.enabled && (
                          <select className="compact" value={m.data_scope} onChange={(e) => patchModule(d.key, { data_scope: e.target.value })}>
                            <option value="SETOR">Dados do setor</option>
                            <option value="COMPARTILHADO">Compartilhado entre setores</option>
                          </select>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            )
          })}
        </Modal>
      )}
    </>
  )
}
