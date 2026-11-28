import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { Radio as RadioIcon, Search, Square, Star } from 'lucide-react'
import type Hls from 'hls.js'

// Rádio online pela Radio Browser API. O áudio vive fora dos componentes para
// continuar tocando ao navegar entre as telas.

export interface Station {
  stationuuid: string
  name: string
  url_resolved: string
  tags: string
  state: string
  country: string
  codec: string
  bitrate: number
  hls: number
}

type Status = 'parado' | 'carregando' | 'tocando' | 'erro'
const CODECS = ['AAC+', 'AAC', 'OGG', 'MP3']
const quality = (e: Station) => {
  const c = CODECS.indexOf(e.codec.toUpperCase())
  const w = e.hls === 1 ? CODECS.length - 1 : c < 0 ? -1 : CODECS.length - c
  return w * 1000 + Math.min(e.bitrate, 320)
}
const key = (n: string) => n.toLowerCase().normalize('NFD').replace(/\p{Diacritic}/gu, '').replace(/^radio\s+/, '').replace(/[^a-z0-9]+/g, ' ').trim()
const FAV = 'erp_radio_favoritas'
const VOL = 'erp_radio_volume'
const DEFAULT_SERVER = 'https://de1.api.radio-browser.info'

class RadioStore {
  current: Station | null = null
  status: Status = 'parado'
  volume = Number(localStorage.getItem(VOL) ?? 0.8)
  favorites: Station[] = (() => { try { return JSON.parse(localStorage.getItem(FAV) ?? '[]') } catch { return [] } })()
  private audio: HTMLAudioElement | null = null
  private hls: Hls | null = null
  private session = 0
  private server: Promise<string> | null = null
  private listeners = new Set<() => void>()
  private version = 0
  subscribe = (l: () => void) => { this.listeners.add(l); return () => this.listeners.delete(l) }
  snapshot = () => this.version
  private emit() { this.version++; this.listeners.forEach((l) => l()) }

  private base() {
    this.server ??= fetch('https://all.api.radio-browser.info/json/servers').then((r) => r.json() as Promise<{ name: string }[]>)
      .then((l) => { const n = [...new Set(l.map((s) => s.name))]; return n.length ? `https://${n[Math.floor(Math.random() * n.length)]}` : DEFAULT_SERVER })
      .catch(() => DEFAULT_SERVER)
    return this.server
  }

  async search(term: string): Promise<Station[]> {
    const p = new URLSearchParams({ order: 'clickcount', reverse: 'true', hidebroken: 'true', limit: '100' })
    if (term.trim()) p.set('name', term.trim())
    else p.set('countrycode', 'BR')
    const r = await fetch(`${await this.base()}/json/stations/search?${p}`)
    if (!r.ok) throw new Error('Não foi possível buscar as rádios agora.')
    const list = (await r.json()) as Station[]
    // Em HTTPS o navegador bloqueia streams HTTP (conteúdo misto).
    const https = location.protocol === 'https:'
    const best = new Map<string, Station>()
    for (const e of list.filter((e) => e.url_resolved && (!https || e.url_resolved.startsWith('https:')) && quality(e) >= 0)) {
      const k = key(e.name)
      const cur = best.get(k)
      if (!cur || quality(e) > quality(cur)) best.set(k, e)
    }
    return [...best.values()].slice(0, 40)
  }

  async play(s: Station) {
    const session = ++this.session
    this.hls?.destroy()
    this.hls = null
    if (!this.audio) {
      this.audio = new Audio()
      this.audio.addEventListener('playing', () => { this.status = 'tocando'; this.emit() })
      this.audio.addEventListener('waiting', () => { this.status = 'carregando'; this.emit() })
      this.audio.addEventListener('error', () => { if (this.audio?.getAttribute('src')) { this.status = 'erro'; this.emit() } })
    }
    this.audio.pause()
    this.audio.removeAttribute('src')
    this.audio.volume = this.volume
    this.current = s
    this.status = 'carregando'
    this.emit()
    try {
      const isHls = s.hls === 1 || s.url_resolved.includes('.m3u8')
      if (isHls && !this.audio.canPlayType('application/vnd.apple.mpegurl')) {
        const { default: H } = await import('hls.js')
        if (session !== this.session) return
        this.hls = new H()
        this.hls.loadSource(s.url_resolved)
        this.hls.attachMedia(this.audio)
      } else {
        this.audio.src = s.url_resolved
      }
      await this.audio.play()
    } catch {
      if (session === this.session) { this.status = 'erro'; this.emit() }
    }
  }

  stop() {
    this.session++
    this.hls?.destroy()
    this.hls = null
    this.audio?.pause()
    this.audio?.removeAttribute('src')
    this.status = 'parado'
    this.emit()
  }

  setVolume(v: number) {
    this.volume = v
    if (this.audio) this.audio.volume = v
    localStorage.setItem(VOL, String(v))
    this.emit()
  }

  toggleFavorite(s: Station) {
    this.favorites = this.favorites.some((f) => f.stationuuid === s.stationuuid) ? this.favorites.filter((f) => f.stationuuid !== s.stationuuid) : [...this.favorites, s]
    localStorage.setItem(FAV, JSON.stringify(this.favorites))
    this.emit()
  }
}

const radio = new RadioStore()

export function RadioButton() {
  useSyncExternalStore(radio.subscribe, radio.snapshot)
  const [open, setOpen] = useState(false)
  const [tab, setTab] = useState<'buscar' | 'favoritas'>(radio.favorites.length ? 'favoritas' : 'buscar')
  const [term, setTerm] = useState('')
  const [list, setList] = useState<Station[] | null>(null)
  const [error, setError] = useState('')
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!open) return
    const t = setTimeout(() => radio.search(term).then((l) => { setList(l); setError('') }).catch((e) => setError(e.message)), 300)
    return () => clearTimeout(t)
  }, [open, term])
  useEffect(() => {
    const close = (e: MouseEvent) => { if (ref.current && !ref.current.contains(e.target as Node)) setOpen(false) }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [])
  const playing = radio.status === 'tocando' || radio.status === 'carregando'
  const shown = tab === 'favoritas' ? radio.favorites : list ?? []
  return (
    <div className="profile-menu" ref={ref}>
      <button className={'icon-btn radio-btn' + (playing ? ' on' : '')} aria-label="Rádio" onClick={() => setOpen(!open)} title={radio.current && playing ? radio.current.name : 'Rádio'}>
        <RadioIcon size={19} />
      </button>
      {open && (
        <div className="dropdown radio-panel">
          {radio.current && (
            <div className="radio-now">
              <div>
                <strong>{radio.current.name}</strong>
                <span className="small muted">{radio.status === 'carregando' ? 'Conectando…' : radio.status === 'erro' ? 'Não foi possível tocar esta rádio.' : radio.status === 'tocando' ? 'Tocando' : 'Parado'}</span>
              </div>
              {playing ? <button className="icon-btn" aria-label="Parar" onClick={() => radio.stop()}><Square size={16} /></button> : <button className="btn btn-sm" onClick={() => radio.play(radio.current!)}>Tocar</button>}
            </div>
          )}
          <input type="range" min={0} max={1} step={0.05} value={radio.volume} onChange={(e) => radio.setVolume(Number(e.target.value))} aria-label="Volume" />
          <div className="segmented full small">
            <button className={tab === 'buscar' ? 'on' : ''} onClick={() => setTab('buscar')}>Buscar</button>
            <button className={tab === 'favoritas' ? 'on' : ''} onClick={() => setTab('favoritas')}>Favoritas ({radio.favorites.length})</button>
          </div>
          {tab === 'buscar' && <div className="search-input"><Search size={14} /><input placeholder="Nome da rádio (vazio: mais ouvidas do Brasil)" value={term} onChange={(e) => setTerm(e.target.value)} /></div>}
          {error && <p className="small danger-text">{error}</p>}
          <ul className="radio-list">
            {shown.map((s) => {
              const fav = radio.favorites.some((f) => f.stationuuid === s.stationuuid)
              return (
                <li key={s.stationuuid} className={radio.current?.stationuuid === s.stationuuid ? 'on' : ''}>
                  <button className="radio-station" onClick={() => radio.play(s)}>
                    <strong>{s.name}</strong>
                    <span className="small muted">{[s.state, s.codec, s.bitrate ? `${s.bitrate} kbps` : ''].filter(Boolean).join(' · ')}</span>
                  </button>
                  <button className="icon-btn" aria-label={fav ? 'Tirar das favoritas' : 'Favoritar'} onClick={() => radio.toggleFavorite(s)}><Star size={15} fill={fav ? 'currentColor' : 'none'} /></button>
                </li>
              )
            })}
            {tab === 'favoritas' && shown.length === 0 && <li className="muted small">Nenhuma favorita. Toque na estrela de uma rádio.</li>}
          </ul>
        </div>
      )}
    </div>
  )
}
