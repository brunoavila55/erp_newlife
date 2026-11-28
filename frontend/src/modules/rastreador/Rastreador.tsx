import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import maplibregl, { type GeoJSONSource, type LayerSpecification, type StyleSpecification } from 'maplibre-gl'
import 'maplibre-gl/dist/maplibre-gl.css'
import { Protocol } from 'pmtiles'
import { layers, namedFlavor } from '@protomaps/basemaps'
import { Pause, Play, Plus } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Field, PageHeader, Toggle } from '../../components/ui'
import { dateTime } from '../../util'
import { ymd } from '../workspace/shared'

const protocol = new Protocol()
maplibregl.addProtocol('pmtiles', protocol.tile)

interface Vehicle {
  id: number
  plate: string
  label: string
  model: string
  color: string
  last: { at: string; lat: number; lon: number; speed: number | null; ignition: boolean | null; address: string } | null
}
interface Point { t: string; lat: number; lon: number; v: number | null; ign: boolean | null; addr: string }
interface Summary { vehicle_id: number; points: number; max_speed: number; km: number; km_source: string; ignition_s: number }
interface Pop { id: number; name: string; lat: number; lon: number; radius_m: number; active: boolean; visits_30d: number }
interface Status { enabled: boolean; paused: boolean; positions: number; oldest: string | null; newest: string | null; has_map: boolean; last_live?: string | null; last_load?: string | null; changed_by: string }

const START: [[number, number], [number, number]] = [[-55.2, -30.9], [-53.4, -29.4]]
const name = (v: Vehicle) => v.label || v.plate || `Veículo ${v.id}`
const hm = (s: number) => `${Math.floor(s / 3600)}h${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}`

/** Rastreador da frota: trilhas do dia, km, replay e POPs (só admin). */
export default function Rastreador() {
  const [day, setDay] = useState(ymd(new Date()))
  const [vehicles, setVehicles] = useState<Vehicle[]>([])
  const [tracks, setTracks] = useState<Record<number, Point[]>>({})
  const [summary, setSummary] = useState<Summary[]>([])
  const [hidden, setHidden] = useState<Set<number>>(new Set())
  const [pops, setPops] = useState<Pop[]>([])
  const [status, setStatus] = useState<Status | null>(null)
  const [error, setError] = useState('')
  const [tab, setTab] = useState<'frota' | 'pops' | 'coleta'>('frota')
  const [t, setT] = useState<number | null>(null)
  const [playing, setPlaying] = useState(false)
  const [picking, setPicking] = useState<Partial<Pop> | null>(null)
  const box = useRef<HTMLDivElement>(null)
  const map = useRef<maplibregl.Map | null>(null)
  const heads = useRef(new Map<number, maplibregl.Marker>())
  const popMarkers = useRef<maplibregl.Marker[]>([])
  const pickingRef = useRef(picking)
  pickingRef.current = picking

  const loadBase = useCallback(() => {
    api.get<Vehicle[]>('/rastreador/veiculos').then(setVehicles).catch((e) => setError(errMsg(e)))
    api.get<Pop[]>('/rastreador/pops').then(setPops).catch(() => {})
    api.get<Status>('/rastreador/status').then(setStatus).catch(() => {})
  }, [])
  useEffect(loadBase, [loadBase])

  useEffect(() => {
    if (!vehicles.length) return
    api.get<{ vehicles: Summary[] }>(`/rastreador/resumo?dia=${day}`).then((r) => setSummary(r.vehicles)).catch(() => {})
    Promise.all(vehicles.map((v) => api.get<Point[]>(`/rastreador/posicoes?veiculo=${v.id}&dia=${day}`).then((p) => [v.id, p] as const)))
      .then((list) => { setTracks(Object.fromEntries(list)); setT(null); setPlaying(false) }).catch((e) => setError(errMsg(e)))
  }, [day, vehicles])

  // Mapa
  useEffect(() => {
    if (!box.current || !status || map.current) return
    const origin = location.origin
    const base: StyleSpecification = status.has_map
      ? {
          version: 8,
          glyphs: `${origin}/rastreador/fonts/{fontstack}/{range}.pbf`,
          sprite: `${origin}/rastreador/sprites/light`,
          sources: { protomaps: { type: 'vector', url: `pmtiles://${origin}/api/rastreador/mapa.pmtiles`, attribution: '© OpenStreetMap' } },
          layers: layers('protomaps', namedFlavor('light'), { lang: 'pt' }) as LayerSpecification[],
        }
      : { version: 8, sources: {}, layers: [{ id: 'fundo', type: 'background', paint: { 'background-color': '#eef1f4' } }] }
    const m = new maplibregl.Map({ container: box.current, style: base, bounds: START, attributionControl: { compact: true } })
    m.addControl(new maplibregl.NavigationControl({ showCompass: false }), 'top-right')
    m.on('load', () => {
      m.addSource('trilhas', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } })
      m.addLayer({ id: 'trilhas-contorno', type: 'line', source: 'trilhas', layout: { 'line-join': 'round', 'line-cap': 'round' }, paint: { 'line-color': '#fff', 'line-width': 6, 'line-opacity': 0.9 } })
      m.addLayer({ id: 'trilhas', type: 'line', source: 'trilhas', layout: { 'line-join': 'round', 'line-cap': 'round' }, paint: { 'line-color': ['get', 'cor'], 'line-width': 3 } })
      m.addSource('pops', { type: 'geojson', data: { type: 'FeatureCollection', features: [] } })
      m.addLayer({ id: 'pops-raio', type: 'circle', source: 'pops', paint: { 'circle-color': '#257de0', 'circle-opacity': 0.12, 'circle-stroke-color': '#257de0', 'circle-stroke-width': 1,
        'circle-radius': ['interpolate', ['exponential', 2], ['zoom'], 10, ['/', ['get', 'r'], 150], 18, ['*', ['get', 'r'], 2]] } })
      setMapReady((x) => x + 1)
    })
    m.on('click', (e) => {
      if (pickingRef.current) setPicking({ ...pickingRef.current, lat: Number(e.lngLat.lat.toFixed(6)), lon: Number(e.lngLat.lng.toFixed(6)) })
    })
    map.current = m
    return () => { m.remove(); map.current = null }
  }, [status])
  const [mapReady, setMapReady] = useState(0)

  // Trilhas
  useEffect(() => {
    const m = map.current
    if (!m || !mapReady) return
    const color = new Map(vehicles.map((v) => [v.id, v.color]))
    const features = Object.entries(tracks)
      .filter(([id, pts]) => !hidden.has(Number(id)) && pts.length > 1)
      .map(([id, pts]) => {
        const upTo = t == null ? pts : pts.filter((p) => new Date(p.t).getTime() / 1000 <= t)
        return { type: 'Feature' as const, properties: { cor: color.get(Number(id)) ?? '#1d5bbf' }, geometry: { type: 'LineString' as const, coordinates: upTo.map((p) => [p.lon, p.lat]) } }
      })
    ;(m.getSource('trilhas') as GeoJSONSource | undefined)?.setData({ type: 'FeatureCollection', features })
    // Cabeças: posição no instante do replay ou a última do dia.
    for (const v of vehicles) {
      const pts = tracks[v.id] ?? []
      let p: Point | undefined = pts[pts.length - 1]
      if (t != null) p = [...pts].reverse().find((x) => new Date(x.t).getTime() / 1000 <= t)
      let mk = heads.current.get(v.id)
      if (!p || hidden.has(v.id)) {
        mk?.remove()
        heads.current.delete(v.id)
        continue
      }
      if (!mk) {
        const el = document.createElement('div')
        el.className = 'tracker-head'
        el.style.setProperty('--cor', v.color)
        el.textContent = name(v)
        mk = new maplibregl.Marker({ element: el, anchor: 'bottom-left' })
        heads.current.set(v.id, mk)
        mk.setLngLat([p.lon, p.lat]).addTo(m)
      }
      mk.setLngLat([p.lon, p.lat])
    }
  }, [tracks, hidden, t, vehicles, mapReady])

  // Enquadra as trilhas do dia
  useEffect(() => {
    const m = map.current
    if (!m || !mapReady) return
    const all = Object.values(tracks).flat()
    if (!all.length) return
    const b = new maplibregl.LngLatBounds()
    all.forEach((p) => b.extend([p.lon, p.lat]))
    m.fitBounds(b, { padding: 60, maxZoom: 15, duration: 0 })
  }, [tracks, mapReady])

  // POPs
  useEffect(() => {
    const m = map.current
    if (!m || !mapReady) return
    const active = pops.filter((p) => p.active)
    ;(m.getSource('pops') as GeoJSONSource | undefined)?.setData({ type: 'FeatureCollection', features: active.map((p) => ({ type: 'Feature', properties: { r: p.radius_m }, geometry: { type: 'Point', coordinates: [p.lon, p.lat] } })) })
    popMarkers.current.forEach((mk) => mk.remove())
    popMarkers.current = active.map((p) => {
      const el = document.createElement('div')
      el.className = 'tracker-pop'
      el.textContent = p.name
      return new maplibregl.Marker({ element: el, anchor: 'top' }).setLngLat([p.lon, p.lat]).addTo(m)
    })
  }, [pops, mapReady])

  // Replay
  const range = useMemo(() => {
    const all = Object.values(tracks).flat().map((p) => new Date(p.t).getTime() / 1000)
    return all.length ? [Math.min(...all), Math.max(...all)] : null
  }, [tracks])
  useEffect(() => {
    if (!playing || !range) return
    const id = setInterval(() => setT((x) => {
      const next = (x ?? range[0]) + 60
      if (next >= range[1]) { setPlaying(false); return range[1] }
      return next
    }), 100)
    return () => clearInterval(id)
  }, [playing, range])

  const sumOf = (id: number) => summary.find((s) => s.vehicle_id === id)
  return (
    <>
      <PageHeader title="Rastreador" subtitle="Por onde a frota andou em cada dia. Só administradores veem (localização de funcionários)." />
      <Alert>{error}</Alert>
      {status && !status.has_map && <Alert kind="info">O mapa de fundo não está instalado: as trilhas aparecem sem ruas. Veja <code>scripts/rastreador-mapa.sh</code>.</Alert>}
      <div className="tracker">
        <aside className="tracker-side card">
          <div className="segmented full">
            <button className={tab === 'frota' ? 'on' : ''} onClick={() => setTab('frota')}>Frota</button>
            <button className={tab === 'pops' ? 'on' : ''} onClick={() => setTab('pops')}>POPs</button>
            <button className={tab === 'coleta' ? 'on' : ''} onClick={() => setTab('coleta')}>Coleta</button>
          </div>
          {tab === 'frota' && (
            <>
              <Field label="Dia"><input type="date" value={day} max={ymd(new Date())} onChange={(e) => setDay(e.target.value)} /></Field>
              {vehicles.length === 0 && <p className="muted small">Nenhum veículo ainda. Eles aparecem na primeira leitura da STC.</p>}
              <ul className="tracker-list">
                {vehicles.map((v) => {
                  const s = sumOf(v.id)
                  return (
                    <li key={v.id}>
                      <label className="check">
                        <input type="checkbox" checked={!hidden.has(v.id)} onChange={(e) => { const h = new Set(hidden); if (e.target.checked) h.delete(v.id); else h.add(v.id); setHidden(h) }} />
                        <i className="swatch" style={{ background: v.color }} /> <strong>{name(v)}</strong>
                      </label>
                      {s ? (
                        <div className="small muted">{s.km} km{s.km_source === 'gps' ? ' (GPS)' : ''} · máx. {s.max_speed} km/h · ligado {hm(s.ignition_s)}</div>
                      ) : <div className="small muted">sem posições no dia</div>}
                      {v.last && <div className="small muted">última: {dateTime(v.last.at)}{v.last.address ? ` · ${v.last.address}` : ''}</div>}
                    </li>
                  )
                })}
              </ul>
            </>
          )}
          {tab === 'pops' && (
            <>
              <button className="btn btn-sm btn-primary" onClick={() => setPicking({ name: '', radius_m: 100, active: true })}><Plus size={14} /> Novo POP</button>
              <p className="muted small">Chegada: 2 min dentro do raio. Saída: a mais de 1,5× o raio. Elas aparecem nas notificações.</p>
              <ul className="tracker-list">
                {pops.map((p) => (
                  <li key={p.id} className={p.active ? '' : 'muted'}>
                    <button className="link strong" onClick={() => setPicking(p)}>{p.name}</button> {!p.active && <Badge kind="muted">desativado</Badge>}
                    <div className="small muted">raio {p.radius_m} m · {p.visits_30d} visita(s) em 30 dias</div>
                  </li>
                ))}
              </ul>
            </>
          )}
          {tab === 'coleta' && status && (
            <div className="small">
              {!status.enabled ? <p className="muted">A coleta da STC está desligada neste ambiente (TRACKER_COLLECT).</p> : (
                <>
                  <Toggle checked={!status.paused} onChange={(v) => api.put('/rastreador/coleta', { paused: !v }).then(loadBase)} label={status.paused ? 'Coleta pausada' : 'Coleta ligada'} />
                  {status.paused && status.changed_by && <p className="muted">Pausada por {status.changed_by}.</p>}
                  <p className="muted">Pause para usar o painel da STC sem ser derrubado (cada login do ERP derruba a sessão do mesmo usuário lá).</p>
                  <dl className="kv">
                    <dt>Leitura ao vivo</dt><dd>{status.last_live ? dateTime(status.last_live) : '—'}</dd>
                    <dt>Carga do histórico</dt><dd>{status.last_load ? dateTime(status.last_load) : '—'}</dd>
                  </dl>
                </>
              )}
              <dl className="kv">
                <dt>Posições guardadas</dt><dd>{status.positions.toLocaleString('pt-BR')}</dd>
                <dt>Desde</dt><dd>{status.oldest ? dateTime(status.oldest) : '—'}</dd>
              </dl>
            </div>
          )}
        </aside>
        <div className="tracker-map">
          <div ref={box} className={'map-box' + (picking ? ' picking' : '')} />
          {range && (
            <div className="replay">
              <button className="icon-btn" aria-label={playing ? 'Pausar' : 'Reproduzir o dia'} onClick={() => { if (t == null || (range && t >= range[1])) setT(range[0]); setPlaying(!playing) }}>{playing ? <Pause size={18} /> : <Play size={18} />}</button>
              <input type="range" min={range[0]} max={range[1]} step={30} value={t ?? range[1]} onChange={(e) => { setPlaying(false); setT(Number(e.target.value)) }} aria-label="Linha do tempo" />
              <span className="mono small">{new Date(((t ?? range[1])) * 1000).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })}</span>
              {t != null && <button className="btn btn-sm" onClick={() => { setT(null); setPlaying(false) }}>Dia inteiro</button>}
            </div>
          )}
          {picking && <div className="pick-hint">Clique no mapa para marcar a posição do POP.</div>}
        </div>
      </div>
      {picking && (
        <PopForm p={picking} onClose={() => setPicking(null)} onSaved={() => { setPicking(null); loadBase() }} />
      )}
    </>
  )
}

function PopForm({ p, onClose, onSaved }: { p: Partial<Pop>; onClose: () => void; onSaved: () => void }) {
  const [error, setError] = useState('')
  const [f, setF] = useState(p)
  useEffect(() => setF((x) => ({ ...x, lat: p.lat, lon: p.lon })), [p.lat, p.lon])
  return (
    <div className="floating-panel card">
      <h2>{p.id ? 'Editar POP' : 'Novo POP'}</h2>
      <Alert>{error}</Alert>
      <Field label="Nome"><input value={f.name ?? ''} autoFocus onChange={(e) => setF({ ...f, name: e.target.value })} /></Field>
      <p className="small">{f.lat != null ? <>Posição: <span className="mono">{f.lat}, {f.lon}</span></> : <span className="muted">Clique no mapa para marcar.</span>}</p>
      <Field label="Raio (m)" hint="Padrão 100 m. Reduza se houver lugar de estacionamento comum ao lado."><input type="number" min={10} max={500} value={f.radius_m ?? 100} onChange={(e) => setF({ ...f, radius_m: Number(e.target.value) })} /></Field>
      {p.id && <Toggle checked={!!f.active} onChange={(v) => setF({ ...f, active: v })} label={f.active ? 'Ativo' : 'Desativado'} />}
      <div className="actions">
        <button className="btn" onClick={onClose}>Cancelar</button>
        <button className="btn btn-primary" onClick={() => (p.id ? api.put(`/rastreador/pops/${p.id}`, f) : api.post('/rastreador/pops', f)).then(onSaved).catch((e) => setError(errMsg(e)))}>Salvar</button>
      </div>
    </div>
  )
}
