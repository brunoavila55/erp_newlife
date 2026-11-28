import { useCallback, useEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { Copy, Maximize, Pause, Play, Plus, Trash2 } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Empty, Field, Modal, PageHeader } from '../../components/ui'
import { isAdmin, useSession } from '../../session'
import { dateTime } from '../../util'
import { ProblemsBoard } from '../monitor/Monitor'
import Topology from '../monitor/Topology'
import type { MapData, MonitorMap } from '../monitor/shared'

type View = 'painel' | 'problemas' | 'topologia' | 'plantao'

const VIEWS: { key: View; name: string; desc: string; module?: string }[] = [
  { key: 'painel', name: 'Painel do NOC', desc: 'Monitores, tickets aguardando, plantão de hoje e avisos.' },
  { key: 'problemas', name: 'Problemas', desc: 'Equipamentos fora do ar, com latência ou em manutenção.', module: 'monitor' },
  { key: 'topologia', name: 'Topologia', desc: 'Mapas com rotação automática.', module: 'monitor' },
  { key: 'plantao', name: 'Plantão', desc: 'Quem está de plantão hoje e nos próximos dias.', module: 'plantao' },
]

interface Screen {
  id: number
  name: string
  view: View
  options: { map_id?: number; rotate_s?: number }
  created_at: string
  last_seen_at: string | null
  last_ip: string
}

/** Escolha da tela e, para admin, os links de telas autorizadas. */
export default function TV() {
  const { user, can } = useSession()
  const nav = useNavigate()
  const [screens, setScreens] = useState<Screen[]>([])
  const [creating, setCreating] = useState(false)
  const [created, setCreated] = useState<string | null>(null)
  const [error, setError] = useState('')
  const admin = isAdmin(user)
  const load = useCallback(() => {
    if (admin) api.get<Screen[]>('/tv/telas').then(setScreens).catch((e) => setError(errMsg(e)))
  }, [admin])
  useEffect(load, [load])
  return (
    <>
      <PageHeader title="Modo TV" subtitle="Telas para o telão, atualizadas sozinhas. Abra aqui com a sua sessão ou cadastre um link para uma TV sem login." />
      <div className="tile-grid">
        {VIEWS.filter((v) => !v.module || can(v.module)).map((v) => (
          <button key={v.key} className="tile tv-tile" onClick={() => nav(`/tv/${v.key}`)}>
            <span><strong>{v.name}</strong><span className="muted small">{v.desc}</span></span>
          </button>
        ))}
      </div>
      {admin && (
        <div className="card flush">
          <div className="card-head pad-h">
            <h2>Telas autorizadas</h2>
            <button className="btn btn-sm btn-primary" onClick={() => setCreating(true)}><Plus size={14} /> Nova tela</button>
          </div>
          <Alert>{error}</Alert>
          {screens.length === 0 ? <div className="empty">Nenhuma tela. Uma tela tem um link próprio, só de leitura, que funciona sem login e pode ser revogado.</div> : (
            <table className="table">
              <thead><tr><th>Tela</th><th>Mostra</th><th>Último acesso</th><th /></tr></thead>
              <tbody>
                {screens.map((s) => (
                  <tr key={s.id}>
                    <td><strong>{s.name}</strong></td>
                    <td>{VIEWS.find((v) => v.key === s.view)?.name}{s.options.rotate_s ? ` · rotação ${s.options.rotate_s}s` : ''}</td>
                    <td className="small">{s.last_seen_at ? `${dateTime(s.last_seen_at)} · ${s.last_ip}` : <span className="muted">nunca</span>}</td>
                    <td className="num"><button className="icon-btn" aria-label="Revogar" title="Revogar (o link para de funcionar)" onClick={() => confirm(`Revogar a tela ${s.name}? O link deixa de funcionar.`) && api.del(`/tv/telas/${s.id}`).then(load)}><Trash2 size={15} /></button></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      )}
      {creating && <ScreenForm onClose={() => setCreating(false)} onCreated={(key) => { setCreating(false); setCreated(key); load() }} />}
      {created && (
        <Modal title="Link da tela" onClose={() => setCreated(null)} footer={<button className="btn btn-primary" onClick={() => setCreated(null)}>Fechar</button>}>
          <p>Abra este endereço no navegador da TV. Ele só aparece agora; guarde-o.</p>
          <div className="input-action">
            <input readOnly className="mono" value={`${location.origin}/tv/tela?chave=${created}`} onFocus={(e) => e.target.select()} />
            <button className="btn btn-sm" onClick={() => navigator.clipboard.writeText(`${location.origin}/tv/tela?chave=${created}`)}><Copy size={13} /> Copiar</button>
          </div>
        </Modal>
      )}
    </>
  )
}

function ScreenForm({ onClose, onCreated }: { onClose: () => void; onCreated: (key: string) => void }) {
  const [f, setF] = useState({ name: '', view: 'painel' as View, map_id: 0, rotate_s: 30 })
  const [maps, setMaps] = useState<MonitorMap[]>([])
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<MonitorMap[]>('/monitor/mapas').then(setMaps).catch(() => {})
  }, [])
  return (
    <Modal title="Nova tela de TV" onClose={onClose}
      footer={<><button className="btn" onClick={onClose}>Cancelar</button><button className="btn btn-primary" onClick={() => api.post<{ key: string }>('/tv/telas', { ...f, rotate_s: f.view === 'topologia' && !f.map_id ? f.rotate_s : 0 }).then((r) => onCreated(r.key)).catch((e) => setError(errMsg(e)))}>Criar link</button></>}>
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.name} autoFocus placeholder="Telão do NOC" onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <Field label="Mostra">
        <select value={f.view} onChange={(e) => setF({ ...f, view: e.target.value as View })}>{VIEWS.map((v) => <option key={v.key} value={v.key}>{v.name}</option>)}</select>
      </Field>
      {f.view === 'topologia' && (
        <>
          <Field label="Mapa">
            <select value={f.map_id} onChange={(e) => setF({ ...f, map_id: Number(e.target.value) })}>
              <option value={0}>Rotação entre todos os mapas</option>
              {maps.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
            </select>
          </Field>
          {!f.map_id && <Field label="Trocar de mapa a cada (segundos)"><input type="number" min={10} max={600} value={f.rotate_s} onChange={(e) => setF({ ...f, rotate_s: Number(e.target.value) })} /></Field>}
        </>
      )}
    </Modal>
  )
}

// ---------- telas ----------

interface TvData {
  view: View
  at: string
  problems?: Parameters<typeof ProblemsBoard>[0]['data']
  maps?: MonitorMap[]
  map?: MapData
  oncall?: { day: string; name: string; kind: string; city: string; period: string | null }[]
  tickets?: { number: number; title: string; requester: string; priority: string; created_at: string }[]
  notices?: { title: string; message: string; level: string }[]
  screen?: { view: View; map_id: number; rotate_s: number }
}

function Clock() {
  const [now, setNow] = useState(new Date())
  useEffect(() => {
    const t = setInterval(() => setNow(new Date()), 1000)
    return () => clearInterval(t)
  }, [])
  return <span className="tv-clock">{now.toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })}<small>{now.toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' })}</small></span>
}

const shiftLabel = (s: { kind: string; city: string; period: string | null }) =>
  s.kind === 'interno' ? `Interno · ${s.period === 'manha' ? 'manhã' : 'tarde'}` : `${s.kind === 'noturno' ? 'Noturno' : 'Domingo'} · ${s.city}`

/** Tela cheia: busca os dados a cada 5 s. Com chave, funciona sem login. */
export function TvScreen({ publicKey }: { publicKey?: string }) {
  const params = useParams()
  const [view, setView] = useState<View>((params.view as View) || 'painel')
  const [data, setData] = useState<TvData | null>(null)
  const [error, setError] = useState('')
  const [mapIdx, setMapIdx] = useState(0)
  const [paused, setPaused] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const maps = data?.maps ?? []
  const fixedMap = data?.screen?.map_id ?? 0
  const rotate = data?.screen?.rotate_s || 30
  const mapId = fixedMap || maps[mapIdx % Math.max(maps.length, 1)]?.id || 0

  const fetchData = useCallback(async () => {
    try {
      const d = publicKey
        ? await api.get<TvData>(`/tv/publico?chave=${encodeURIComponent(publicKey)}&mapa=${mapId}`)
        : await api.get<TvData>(`/tv/dados?tela=${view}&mapa=${mapId}`)
      setData(d)
      if (d.screen) setView(d.screen.view)
      setError('')
    } catch (e) {
      setError(errMsg(e))
    }
  }, [publicKey, view, mapId])
  useEffect(() => {
    fetchData()
    const t = setInterval(fetchData, 5000)
    return () => clearInterval(t)
  }, [fetchData])
  useEffect(() => {
    if (view !== 'topologia' || fixedMap || paused || maps.length < 2) return
    const t = setInterval(() => setMapIdx((i) => i + 1), rotate * 1000)
    return () => clearInterval(t)
  }, [view, fixedMap, paused, maps.length, rotate])

  const title = VIEWS.find((v) => v.key === view)?.name
  return (
    <div className="tv" ref={box}>
      <header className="tv-head">
        <strong>New Life · {title}{view === 'topologia' && data?.map ? ` · ${data.map.map.name}` : ''}</strong>
        <span className="tv-actions">
          {view === 'topologia' && !fixedMap && maps.length > 1 && (
            <button className="icon-btn" onClick={() => setPaused(!paused)} aria-label={paused ? 'Retomar rotação' : 'Pausar rotação'}>{paused ? <Play size={18} /> : <Pause size={18} />}</button>
          )}
          <button className="icon-btn" aria-label="Tela cheia" onClick={() => (document.fullscreenElement ? document.exitFullscreen() : box.current?.requestFullscreen())}><Maximize size={18} /></button>
          {!publicKey && <Link to="/tv" className="small tv-back">sair</Link>}
          <Clock />
        </span>
      </header>
      {error && <div className="tv-error">{error} {data && <span>· mostrando os últimos dados de {new Date(data.at).toLocaleTimeString('pt-BR')}</span>}</div>}
      {!data ? <p className="tv-wait">Carregando…</p> : (
        <main className="tv-body">
          {(view === 'problemas' || view === 'painel') && data.problems && (
            <section className={view === 'painel' ? 'tv-main' : ''}>
              <ProblemsBoard data={data.problems} big />
            </section>
          )}
          {view === 'painel' && (
            <aside className="tv-side">
              <section>
                <h2>Tickets aguardando ({data.tickets?.length ?? 0})</h2>
                {data.tickets?.length ? data.tickets.map((t) => (
                  <div key={t.number} className={'tv-ticket prio-' + t.priority}><span>#{t.number}</span> {t.title}<small>{t.requester}</small></div>
                )) : <p className="muted">Nenhum.</p>}
              </section>
              <section>
                <h2>Plantão hoje</h2>
                {data.oncall?.length ? data.oncall.map((s, i) => <div key={i} className="tv-shift"><strong>{s.name}</strong> <small>{shiftLabel(s)}</small></div>) : <p className="muted">Ninguém escalado.</p>}
              </section>
              {data.notices && data.notices.length > 0 && (
                <section>
                  <h2>Avisos</h2>
                  {data.notices.map((n, i) => <div key={i} className={'tv-notice notice-' + n.level}><strong>{n.title}</strong> {n.message}</div>)}
                </section>
              )}
            </aside>
          )}
          {view === 'topologia' && (data.map ? <Topology data={data.map} compact /> : <Empty>Nenhum mapa cadastrado.</Empty>)}
          {view === 'plantao' && (
            <div className="tv-oncall">
              {groupDays(data.oncall ?? []).map(([day, list]) => (
                <section key={day}>
                  <h2>{new Date(day + 'T12:00').toLocaleDateString('pt-BR', { weekday: 'long', day: '2-digit', month: '2-digit' })}</h2>
                  {list.map((s, i) => <div key={i} className="tv-shift"><strong>{s.name}</strong> <small>{shiftLabel(s)}</small></div>)}
                </section>
              ))}
              {(data.oncall ?? []).length === 0 && <p className="muted">Ninguém escalado nos próximos dias.</p>}
            </div>
          )}
        </main>
      )}
    </div>
  )
}

function groupDays<T extends { day: string }>(list: T[]): [string, T[]][] {
  const m = new Map<string, T[]>()
  for (const s of list) m.set(s.day, [...(m.get(s.day) ?? []), s])
  return [...m.entries()]
}
