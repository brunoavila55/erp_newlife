import { useEffect, useState } from 'react'
import { Plus } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Loading, PageHeader } from '../../components/ui'
import { useSession } from '../../session'
import type { City } from '../../types'

export default function Cidades() {
  const { reload } = useSession()
  const [list, setList] = useState<City[] | null>(null)
  const [error, setError] = useState('')
  const [name, setName] = useState('')

  const load = () => api.get<City[]>('/cidades').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
  }, [])

  const save = async (c: City) => {
    setError('')
    try {
      await api.put(`/cidades/${c.id}`, c)
      load()
      reload()
    } catch (e) {
      setError(errMsg(e))
      load()
    }
  }

  if (!list) return error ? <Alert>{error}</Alert> : <Loading />
  return (
    <>
      <PageHeader title="Cidades" subtitle="O estoque é separado por cidade. Técnicos e estoquistas operam apenas a cidade da própria conta." />
      <Alert>{error}</Alert>
      <form
        className="card inline-form"
        onSubmit={async (e) => {
          e.preventDefault()
          setError('')
          try {
            await api.post('/cidades', { name, position: list.length + 1 })
            setName('')
            load()
            reload()
          } catch (err) {
            setError(errMsg(err))
          }
        }}
      >
        <input placeholder="Nome da nova cidade" value={name} onChange={(e) => setName(e.target.value)} required />
        <button className="btn btn-primary"><Plus size={16} /> Adicionar</button>
      </form>
      <div className="card flush">
        <table className="table">
          <thead><tr><th>Cidade</th><th>Sigla (planos)</th><th>Situação</th><th /></tr></thead>
          <tbody>
            {list.map((c) => (
              <tr key={c.id}>
                <td>
                  <input
                    className="cell-input"
                    defaultValue={c.name}
                    onBlur={(e) => e.target.value.trim() && e.target.value !== c.name && save({ ...c, name: e.target.value })}
                  />
                </td>
                <td>
                  <input
                    className="cell-input short-input"
                    defaultValue={c.abbreviation ?? ''}
                    placeholder="SGB"
                    maxLength={5}
                    onBlur={(e) => e.target.value.toUpperCase() !== (c.abbreviation ?? '') && save({ ...c, abbreviation: e.target.value.toUpperCase() })}
                  />
                </td>
                <td>{c.active ? <Badge kind="ok">Ativa</Badge> : <Badge kind="muted">Desativada</Badge>}</td>
                <td className="num">
                  <button className="btn btn-sm" onClick={() => save({ ...c, active: !c.active })}>{c.active ? 'Desativar' : 'Reativar'}</button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  )
}
