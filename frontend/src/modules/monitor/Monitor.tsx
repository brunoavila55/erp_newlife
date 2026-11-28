import { useCallback, useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { Plus, Search, Trash2, Tv } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader, Toggle } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import Detail from './Detail'
import Topology from './Topology'
import { STATE, since, type Equipment, type MapData, type MonitorMap } from './shared'

type Tab = 'problemas' | 'topologia' | 'equipamentos' | 'config'

export default function Monitor() {
  const { user } = useSession()
  const [params, setParams] = useSearchParams()
  const tab = (params.get('aba') as Tab) || 'problemas'
  const [detail, setDetail] = useState<number | null>(null)
  const [editing, setEditing] = useState<Partial<Equipment> | null>(null)
  const [tick, setTick] = useState(0)
  useEffect(() => {
    const t = setInterval(() => setTick((x) => x + 1), 5000)
    return () => clearInterval(t)
  }, [])
  const set = (t: Tab) => setParams({ aba: t })
  return (
    <>
      <PageHeader title="Monitor" subtitle="Disponibilidade (ping) dos equipamentos. Atualiza a cada 5 segundos."
        actions={<Link className="btn" to="/tv"><Tv size={16} /> Modo TV</Link>} />
      <div className="segmented tabs">
        <button className={tab === 'problemas' ? 'on' : ''} onClick={() => set('problemas')}>Problemas</button>
        <button className={tab === 'topologia' ? 'on' : ''} onClick={() => set('topologia')}>Topologia</button>
        <button className={tab === 'equipamentos' ? 'on' : ''} onClick={() => set('equipamentos')}>Equipamentos</button>
        {isAdmin(user) && <button className={tab === 'config' ? 'on' : ''} onClick={() => set('config')}>Configurações</button>}
      </div>
      {tab === 'problemas' && <Problems tick={tick} onOpen={setDetail} />}
      {tab === 'topologia' && <MapsView tick={tick} onOpen={setDetail} />}
      {tab === 'equipamentos' && <EquipmentList tick={tick} onOpen={setDetail} />}
      {tab === 'config' && isAdmin(user) && <Config onEdit={setEditing} />}
      {detail && <Detail id={detail} onClose={() => setDetail(null)} onEdit={(e) => { setDetail(null); setEditing(e) }} />}
      {editing && <EquipmentForm eq={editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); setTick((x) => x + 1) }} />}
    </>
  )
}

interface ProblemsData {
  total: number
  counts: Partial<Record<keyof typeof STATE, number>>
  problems: Equipment[]
}

export function ProblemsBoard({ data, onOpen, big }: { data: ProblemsData; onOpen?: (id: number) => void; big?: boolean }) {
  const c = data.counts
  return (
    <>
      <div className={'action-row' + (big ? ' tv-counters' : '')}>
        <div className={'action-card' + ((c.offline ?? 0) > 0 ? ' alarm' : '')}><strong>{c.offline ?? 0}</strong><span>fora do ar</span></div>
        <div className={'action-card' + ((c.latencia ?? 0) + (c.atrasado ?? 0) > 0 ? ' attention' : '')}><strong>{(c.latencia ?? 0) + (c.atrasado ?? 0)}</strong><span>latência alta ou atrasado</span></div>
        <div className="action-card"><strong>{c.manutencao ?? 0}</strong><span>em manutenção</span></div>
        <div className="action-card"><strong>{c.online ?? 0}</strong><span>disponíveis de {data.total}</span></div>
      </div>
      {data.problems.length === 0 ? (
        <div className="all-good">Tudo disponível.</div>
      ) : (
        <div className={'problem-list' + (big ? ' big' : '')}>
          {data.problems.map((e) => (
            <button key={e.id} className={'problem state-' + e.state} onClick={() => onOpen?.(e.id)} disabled={!onOpen}>
              <span className="state-dot" style={{ background: STATE[e.state].color }} />
              <span className="problem-name"><strong>{e.name}</strong><span className="muted small mono">{e.target}</span></span>
              <span className="problem-state">{STATE[e.state].label}{e.state === 'latencia' && e.latency_ms != null && ` · ${e.latency_ms} ms`}</span>
              <span className="muted small">{e.state === 'manutencao' && e.maintenance_until ? `até ${new Date(e.maintenance_until).toLocaleString('pt-BR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' })}` : since(e.status_since)}</span>
            </button>
          ))}
        </div>
      )}
    </>
  )
}

function useMaps(tick?: number) {
  const [maps, setMaps] = useState<MonitorMap[]>([])
  useEffect(() => {
    api.get<MonitorMap[]>('/monitor/mapas').then(setMaps).catch(() => {})
  }, [tick])
  return maps
}

function Problems({ tick, onOpen }: { tick: number; onOpen: (id: number) => void }) {
  const maps = useMaps()
  const [mapId, setMapId] = useState(0)
  const [data, setData] = useState<ProblemsData | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<ProblemsData>(`/monitor/problemas?mapa=${mapId}`).then((d) => { setData(d); setError('') }).catch((e) => setError(errMsg(e)))
  }, [tick, mapId])
  return (
    <>
      {maps.length > 1 && (
        <div className="filters">
          <select value={mapId} onChange={(e) => setMapId(Number(e.target.value))}>
            <option value={0}>Todos os mapas</option>
            {maps.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
          </select>
        </div>
      )}
      <Alert>{error}</Alert>
      {!data ? <Loading /> : data.total === 0 ? <Empty>Nenhum equipamento monitorado ainda. Um admin cadastra em Configurações.</Empty> : <ProblemsBoard data={data} onOpen={onOpen} />}
    </>
  )
}

function MapsView({ tick, onOpen }: { tick: number; onOpen: (id: number) => void }) {
  const maps = useMaps(tick)
  const [mapId, setMapId] = useState(0)
  const [data, setData] = useState<MapData | null>(null)
  const current = mapId || maps[0]?.id || 0
  useEffect(() => {
    if (current) api.get<MapData>(`/monitor/mapas/${current}`).then(setData).catch(() => {})
  }, [current, tick])
  if (maps.length === 0) return <Empty>Nenhum mapa. Um admin cria em Configurações.</Empty>
  return (
    <>
      <div className="map-tabs">
        {maps.map((m) => (
          <button key={m.id} className={m.id === current ? 'on' : ''} onClick={() => setMapId(m.id)}>
            {m.name} {m.offline > 0 && <Badge kind="danger">{m.offline}</Badge>}
          </button>
        ))}
      </div>
      {data && data.map.id === current ? <Topology data={data} onSelect={onOpen} /> : <Loading />}
    </>
  )
}

function EquipmentList({ tick, onOpen }: { tick: number; onOpen: (id: number) => void }) {
  const [list, setList] = useState<Equipment[] | null>(null)
  const [q, setQ] = useState('')
  const [state, setState] = useState('')
  useEffect(() => {
    api.get<Equipment[]>('/monitor/equipamentos').then(setList).catch(() => {})
  }, [tick])
  const filtered = useMemo(() => (list ?? []).filter((e) => (!state || e.state === state) && (!q || `${e.name} ${e.target} ${e.model}`.toLowerCase().includes(q.toLowerCase()))), [list, q, state])
  if (!list) return <Loading />
  return (
    <>
      <div className="filters">
        <div className="search-input"><Search size={15} /><input placeholder="Nome, IP ou modelo" value={q} onChange={(e) => setQ(e.target.value)} /></div>
        <select value={state} onChange={(e) => setState(e.target.value)}>
          <option value="">Todas as situações</option>
          {Object.entries(STATE).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
        </select>
      </div>
      {filtered.length === 0 ? <Empty>Nenhum equipamento.</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>Equipamento</th><th>IP / host</th><th>Situação</th><th className="num">Latência</th><th>Verificado</th></tr></thead>
            <tbody>
              {filtered.map((e) => (
                <tr key={e.id} onClick={() => onOpen(e.id)}>
                  <td><span className="state-dot" style={{ background: STATE[e.state].color }} /> <strong>{e.name}</strong><div className="muted small">{[e.manufacturer, e.model].filter(Boolean).join(' · ')}</div></td>
                  <td className="mono">{e.target}</td>
                  <td><Badge kind={STATE[e.state].tone}>{STATE[e.state].label}</Badge></td>
                  <td className="num">{e.latency_ms != null && e.state !== 'offline' ? `${e.latency_ms} ms` : '—'}</td>
                  <td className="small muted">{since(e.checked_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}

// ---------- configurações (admin) ----------

function Config({ onEdit }: { onEdit: (e: Partial<Equipment>) => void }) {
  const [tick, setTick] = useState(0)
  const maps = useMaps(tick)
  const [editMap, setEditMap] = useState<Partial<MonitorMap> | null>(null)
  const [mapLinks, setMapLinks] = useState<MonitorMap | null>(null)
  const [list, setList] = useState<Equipment[]>([])
  const [archived, setArchived] = useState(false)
  const [error, setError] = useState('')
  const load = useCallback(() => api.get<Equipment[]>(`/monitor/equipamentos${archived ? '?arquivados=1' : ''}`).then(setList).catch((e) => setError(errMsg(e))), [archived])
  useEffect(() => {
    load()
  }, [load, tick])
  return (
    <>
      <Alert>{error}</Alert>
      <div className="card">
        <div className="card-head">
          <h2>Mapas</h2>
          <button className="btn btn-sm btn-primary" onClick={() => setEditMap({ name: '', description: '', position: maps.length })}><Plus size={14} /> Novo mapa</button>
        </div>
        {maps.length === 0 ? <p className="muted">Crie um mapa antes de cadastrar equipamentos (ex.: Backbone, POPs Bagé).</p> : (
          <table className="table">
            <tbody>
              {maps.map((m) => (
                <tr key={m.id}>
                  <td><strong>{m.name}</strong><div className="muted small">{m.description}</div></td>
                  <td>{m.nodes} equipamento(s)</td>
                  <td className="num actions-cell">
                    <button className="btn btn-sm" onClick={() => setMapLinks(m)}>Conexões</button>
                    <button className="btn btn-sm" onClick={() => setEditMap(m)}>Editar</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      <div className="card flush">
        <div className="card-head pad-h">
          <h2>Equipamentos</h2>
          <span className="actions">
            <Toggle checked={archived} onChange={setArchived} label="Mostrar arquivados" />
            <button className="btn btn-sm btn-primary" disabled={maps.length === 0} onClick={() => onEdit({ interval_s: 15, timeout_s: 3, latency_limit_ms: 100, active: true })}><Plus size={14} /> Novo equipamento</button>
          </span>
        </div>
        <table className="table clickable">
          <tbody>
            {list.map((e) => (
              <tr key={e.id} className={e.archived ? 'inactive' : ''} onClick={() => onEdit(e)}>
                <td><span className="state-dot" style={{ background: STATE[e.state].color }} /> <strong>{e.name}</strong></td>
                <td className="mono">{e.target}</td>
                <td className="small">{e.maps.map((id) => maps.find((m) => m.id === id)?.name).filter(Boolean).join(', ') || <span className="muted">sem mapa</span>}</td>
                <td className="small">{e.open_ticket ? 'Abre ticket' : ''}{e.archived && <Badge kind="muted">Arquivado</Badge>}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {editMap && (
        <MapForm m={editMap} onClose={() => setEditMap(null)} onSaved={() => { setEditMap(null); setTick((x) => x + 1) }} />
      )}
      {mapLinks && <LinksEditor m={mapLinks} onClose={() => { setMapLinks(null); setTick((x) => x + 1) }} />}
    </>
  )
}

function MapForm({ m, onClose, onSaved }: { m: Partial<MonitorMap>; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState(m)
  const [error, setError] = useState('')
  return (
    <Modal title={m.id ? 'Editar mapa' : 'Novo mapa'} onClose={onClose}
      footer={
        <>
          {m.id && <button className="btn btn-danger-ghost" onClick={() => confirm('Excluir o mapa? Os equipamentos continuam cadastrados.') && api.del(`/monitor/mapas/${m.id}`).then(onSaved)}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={() => (f.id ? api.put(`/monitor/mapas/${f.id}`, f) : api.post('/monitor/mapas', f)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.name ?? ''} autoFocus onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <Field label="Descrição"><input value={f.description ?? ''} onChange={(e) => setF({ ...f, description: e.target.value })} /></Field>
      <Field label="Ordem"><input type="number" value={f.position ?? 0} onChange={(e) => setF({ ...f, position: Number(e.target.value) })} /></Field>
    </Modal>
  )
}

function LinksEditor({ m, onClose }: { m: MonitorMap; onClose: () => void }) {
  const [data, setData] = useState<MapData | null>(null)
  const [all, setAll] = useState<Equipment[]>([])
  const [error, setError] = useState('')
  const [add, setAdd] = useState({ monitor: 0, parent: 0 })
  const [link, setLink] = useState({ source: 0, target: 0 })
  const load = useCallback(() => api.get<MapData>(`/monitor/mapas/${m.id}`).then(setData).catch((e) => setError(errMsg(e))), [m.id])
  useEffect(() => {
    load()
    api.get<Equipment[]>('/monitor/equipamentos').then(setAll).catch(() => {})
  }, [load])
  const name = (id: number) => all.find((e) => e.id === id)?.name ?? `#${id}`
  const run = (p: Promise<unknown>) => p.then(() => { setError(''); load() }).catch((e) => setError(errMsg(e)))
  if (!data) return null
  const inMap = data.nodes
  return (
    <Modal wide title={`Conexões: ${m.name}`} onClose={onClose}>
      <Alert>{error}</Alert>
      <p className="muted small">Cada equipamento tem no máximo um pai em cada mapa (sem ciclos). Enlaces adicionais desenham anéis e redundâncias.</p>
      <h3>Incluir equipamento no mapa</h3>
      <div className="inline-form">
        <select value={add.monitor} onChange={(e) => setAdd({ ...add, monitor: Number(e.target.value) })}>
          <option value={0}>Equipamento…</option>
          {all.filter((e) => !inMap.some((n) => n.id === e.id)).map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
        </select>
        <select value={add.parent} onChange={(e) => setAdd({ ...add, parent: Number(e.target.value) })}>
          <option value={0}>Sem pai (raiz)</option>
          {all.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
        </select>
        <button className="btn btn-primary" disabled={!add.monitor} onClick={() => run(api.post(`/monitor/mapas/${m.id}/nos`, { monitor_id: add.monitor, parent_id: add.parent || null }))}>Incluir</button>
      </div>
      <h3>Enlace adicional</h3>
      <div className="inline-form">
        <select value={link.source} onChange={(e) => setLink({ ...link, source: Number(e.target.value) })}>
          <option value={0}>De…</option>
          {inMap.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
        </select>
        <select value={link.target} onChange={(e) => setLink({ ...link, target: Number(e.target.value) })}>
          <option value={0}>Para…</option>
          {inMap.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
        </select>
        <button className="btn" disabled={!link.source || !link.target} onClick={() => run(api.post(`/monitor/mapas/${m.id}/enlaces`, { ...link, hierarchy: false }))}>Ligar</button>
        <button className="btn" disabled={!link.source || !link.target} onClick={() => run(api.post(`/monitor/mapas/${m.id}/enlaces`, { ...link, hierarchy: true }))} title="O primeiro vira pai do segundo">Definir como pai</button>
      </div>
      <h3>No mapa ({inMap.length})</h3>
      <table className="table">
        <tbody>
          {inMap.map((n) => {
            const parent = data.links.find((l) => l.hierarchy && l.target === n.id)
            const extras = data.links.filter((l) => !l.hierarchy && (l.source === n.id))
            return (
              <tr key={n.id}>
                <td><strong>{n.name}</strong></td>
                <td className="small">{parent ? <>pai: {name(parent.source)} <button className="link danger-text" onClick={() => run(api.del(`/monitor/enlaces/${parent.id}`))}>remover</button></> : <span className="muted">raiz</span>}
                  {extras.map((x) => <div key={x.id}>↔ {name(x.target)} <button className="link danger-text" onClick={() => run(api.del(`/monitor/enlaces/${x.id}`))}>remover</button></div>)}
                </td>
                <td className="num"><button className="icon-btn" aria-label="Tirar do mapa" title="Tirar do mapa" onClick={() => run(api.del(`/monitor/mapas/${m.id}/nos/${n.id}`))}><Trash2 size={14} /></button></td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </Modal>
  )
}

function EquipmentForm({ eq, onClose, onSaved }: { eq: Partial<Equipment>; onClose: () => void; onSaved: () => void }) {
  const maps = useMaps()
  const [all, setAll] = useState<Equipment[]>([])
  const [sectors, setSectors] = useState<{ id: number; name: string }[]>([])
  const [f, setF] = useState({ ...eq, access_user: '', notes: '', backup_text: '', password: '', map_id: 0, parent_id: 0 })
  const [changePass, setChangePass] = useState(!eq.id)
  const [photos, setPhotos] = useState<{ id: number; category: string; name: string }[]>([])
  const [error, setError] = useState('')
  const loadDetail = useCallback(() => {
    if (!eq.id) return
    api.get<{ access_user: string; notes: string; photos: { id: number; category: string; name: string }[] }>(`/monitor/equipamentos/${eq.id}`).then((d) => {
      setF((x) => ({ ...x, access_user: d.access_user, notes: d.notes }))
      setPhotos(d.photos)
    })
  }, [eq.id])
  useEffect(() => {
    api.get<Equipment[]>('/monitor/equipamentos').then(setAll).catch(() => {})
    api.get<{ id: number; name: string }[]>('/monitor/setores-ticket').then(setSectors).catch(() => {})
    loadDetail()
  }, [loadDetail])
  useEffect(() => {
    if (!f.map_id && maps[0]) setF((x) => ({ ...x, map_id: maps[0].id }))
  }, [maps, f.map_id])

  const save = async () => {
    const body: Record<string, unknown> = {
      name: f.name, target: f.target, manufacturer: f.manufacturer ?? '', model: f.model ?? '', access_user: f.access_user, notes: f.notes,
      interval_s: f.interval_s, timeout_s: f.timeout_s, latency_limit_ms: f.latency_limit_ms, open_ticket: !!f.open_ticket,
      ticket_sector_id: f.open_ticket ? f.ticket_sector_id : null, active: f.active ?? true, map_id: f.map_id, parent_id: f.parent_id || null,
    }
    // Na edição, backup vazio mantém o atual (o campo não é enviado).
    if (f.backup_text) body.backup_text = f.backup_text
    if (changePass) body.password = f.password
    try {
      if (eq.id) await api.put(`/monitor/equipamentos/${eq.id}`, body)
      else await api.post('/monitor/equipamentos', body)
      onSaved()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  const upload = async (file: File | undefined, category: string) => {
    if (!file || !eq.id) return
    const form = new FormData()
    form.set('category', category)
    form.set('foto', file)
    try {
      await api.post(`/monitor/equipamentos/${eq.id}/fotos`, form)
      loadDetail()
    } catch (e) {
      setError(errMsg(e))
    }
  }

  return (
    <Modal wide title={eq.id ? `Editar ${eq.name}` : 'Novo equipamento'} onClose={onClose}
      footer={
        <>
          {eq.id && (
            <button className="btn btn-danger-ghost" onClick={() => confirm(eq.archived ? 'Reativar este equipamento?' : 'Arquivar? Ele sai dos mapas e para de ser verificado; tickets e histórico ficam.') &&
              api.post(`/monitor/equipamentos/${eq.id}/arquivar`, { archived: !eq.archived }).then(onSaved).catch((e) => setError(errMsg(e)))}>
              {eq.archived ? 'Reativar' : 'Arquivar'}
            </button>
          )}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={save}>Salvar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <div className="form-grid">
        <Field label="Nome"><input value={f.name ?? ''} autoFocus onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
        <Field label="IP ou host"><input className="mono" value={f.target ?? ''} placeholder="10.0.0.1" onChange={(e) => setF({ ...f, target: e.target.value.trim() })} /></Field>
        {!eq.id && (
          <>
            <Field label="Mapa (obrigatório)">
              <select value={f.map_id} onChange={(e) => setF({ ...f, map_id: Number(e.target.value) })}>{maps.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</select>
            </Field>
            <Field label="Equipamento pai" hint="Se o pai estiver em outro mapa, ele entra neste também.">
              <select value={f.parent_id} onChange={(e) => setF({ ...f, parent_id: Number(e.target.value) })}>
                <option value={0}>Sem pai (raiz)</option>
                {all.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
              </select>
            </Field>
          </>
        )}
        <Field label="Fabricante"><input value={f.manufacturer ?? ''} onChange={(e) => setF({ ...f, manufacturer: e.target.value })} /></Field>
        <Field label="Modelo"><input value={f.model ?? ''} onChange={(e) => setF({ ...f, model: e.target.value })} /></Field>
        <Field label="Usuário de acesso"><input value={f.access_user} autoComplete="off" onChange={(e) => setF({ ...f, access_user: e.target.value })} /></Field>
        <Field label="Senha de acesso" hint="Guardada cifrada. Quem consulta o monitor pode revelar e copiar.">
          {changePass ? (
            <input type="password" autoComplete="new-password" value={f.password} placeholder={eq.id ? 'Deixe vazio para apagar' : ''} onChange={(e) => setF({ ...f, password: e.target.value })} />
          ) : <button type="button" className="btn btn-sm" onClick={() => setChangePass(true)}>Trocar senha</button>}
        </Field>
      </div>
      <h3>Verificação</h3>
      <div className="form-grid three">
        <Field label="Intervalo (s)"><input type="number" min={15} value={f.interval_s} onChange={(e) => setF({ ...f, interval_s: Number(e.target.value) })} /></Field>
        <Field label="Tempo limite (s)"><input type="number" min={1} max={60} value={f.timeout_s} onChange={(e) => setF({ ...f, timeout_s: Number(e.target.value) })} /></Field>
        <Field label="Latência alta acima de (ms)"><input type="number" min={1} value={f.latency_limit_ms} onChange={(e) => setF({ ...f, latency_limit_ms: Number(e.target.value) })} /></Field>
      </div>
      <Toggle checked={!!f.open_ticket} onChange={(v) => setF({ ...f, open_ticket: v })} label="Abrir ticket quando cair (um atendimento por equipamento, acumulando as quedas)" />
      {f.open_ticket && (
        <Field label="Setor que recebe o ticket">
          <select value={f.ticket_sector_id ?? ''} onChange={(e) => setF({ ...f, ticket_sector_id: Number(e.target.value) })}>
            <option value="">Escolha…</option>
            {sectors.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        </Field>
      )}
      {eq.id && <Toggle checked={f.active ?? true} onChange={(v) => setF({ ...f, active: v })} label={f.active ?? true ? 'Verificação ligada' : 'Verificação desligada'} />}
      <Field label="Observações"><textarea rows={2} value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} /></Field>
      <Field label={eq.id ? 'Backup em texto (MikroTik) — vazio mantém o atual' : 'Backup em texto (MikroTik)'}>
        <textarea rows={3} className="mono" value={f.backup_text} onChange={(e) => setF({ ...f, backup_text: e.target.value })} />
      </Field>
      {eq.id ? (
        <>
          <h3>Fotos</h3>
          <div className="photo-strip">
            {photos.map((p) => (
              <div key={p.id}>
                <img className="thumb-lg" src={`/api/monitor/fotos/${p.id}`} alt={p.name} />
                <span className="small muted">{p.category} <button className="link danger-text" onClick={() => api.del(`/monitor/fotos/${p.id}`).then(loadDetail)}>excluir</button></span>
              </div>
            ))}
          </div>
          <div className="actions">
            {(['principal', 'geral', 'backup'] as const).map((c) => (
              <label key={c} className="btn btn-sm file-btn">
                + {c === 'principal' ? 'Foto principal' : c === 'geral' ? 'Foto do local' : 'Print de backup'}
                <input type="file" accept="image/png,image/jpeg,image/webp" hidden onChange={(e) => { upload(e.target.files?.[0], c); e.target.value = '' }} />
              </label>
            ))}
          </div>
        </>
      ) : <p className="muted small">Fotos podem ser adicionadas depois de salvar.</p>}
    </Modal>
  )
}
