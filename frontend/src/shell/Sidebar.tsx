import { useEffect, useMemo, useState } from 'react'
import { NavLink, useLocation } from 'react-router-dom'
import { ChevronDown, ChevronsLeft, ChevronsRight, Search, X } from 'lucide-react'
import type { NavGroup, NavItem } from '../types'
import { Icon } from './icons'
import logo from '../assets/brand/logo-branca.png'
import marca from '../assets/brand/marca-branca.png'

const OPEN_KEY = 'erp_menu_aberto'
const CONFIG_BUSCA = 'configuracoes-busca'
/** Tela que reúne os cadastros e ajustes, fora do menu do dia a dia. */
export const CONFIG_ROTA = '/configuracoes'

const norm = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()

/** Itens de uma categoria: soltos ou reunidos num submenu (campo `grupo`). */
type Entry = { kind: 'item'; item: NavItem } | { kind: 'sub'; key: string; nome: string; itens: NavItem[] }

function entries(g: NavGroup): Entry[] {
  const out: Entry[] = []
  const subs = new Map<string, Entry & { kind: 'sub' }>()
  for (const it of g.itens) {
    if (!it.grupo) {
      out.push({ kind: 'item', item: it })
      continue
    }
    let sub = subs.get(it.grupo)
    if (!sub) {
      sub = { kind: 'sub', key: `${g.key}/${it.grupo}`, nome: it.grupo, itens: [] }
      subs.set(it.grupo, sub)
      out.push(sub)
    }
    sub.itens.push(it)
  }
  return out
}

/** Encontra o item do menu que corresponde à rota atual (o prefixo mais longo). */
export function currentItem(items: NavItem[], path: string) {
  let best: NavItem | undefined
  for (const it of items) {
    // A raiz de um módulo (ex.: /estoque, que tem /estoque/lotes abaixo) só vale na rota exata.
    const match = it.rota === '/' || isRoot(items, it) ? path === it.rota : path === it.rota || path.startsWith(it.rota + '/')
    if (match && (!best || it.rota.length > best.rota.length)) best = it
  }
  return best
}

function isRoot(items: NavItem[], it: NavItem) {
  return items.some((o) => o.rota !== it.rota && o.rota.startsWith(it.rota + '/'))
}

function readOpen(): Set<string> {
  try {
    return new Set(JSON.parse(localStorage.getItem(OPEN_KEY) ?? '[]'))
  } catch {
    return new Set()
  }
}

export default function Sidebar({ groups, config, collapsed, onToggleCollapse, onCloseMobile }: {
  groups: NavGroup[]
  /** Telas de configuração: ficam atrás do link Configurações, no pé do menu. */
  config: NavGroup[]
  collapsed: boolean
  onToggleCollapse: () => void
  onCloseMobile: () => void
}) {
  const loc = useLocation()
  const [query, setQuery] = useState('')
  const [open, setOpen] = useState<Set<string>>(readOpen)
  const all = useMemo(() => groups.flatMap((g) => g.itens), [groups])
  const here = currentItem(all, loc.pathname)
  const cfgItems = useMemo(() => config.flatMap((g) => g.itens), [config])
  const inConfig = loc.pathname === CONFIG_ROTA || (!here && !!currentItem(cfgItems, loc.pathname))

  // Abre a categoria (e o submenu) da tela atual, sem fechar as outras.
  useEffect(() => {
    if (!here) return
    const g = groups.find((x) => x.itens.includes(here))
    if (!g) return
    setOpen((prev) => {
      const keys = [g.key, ...(here.grupo ? [`${g.key}/${here.grupo}`] : [])]
      if (keys.every((k) => prev.has(k))) return prev
      const next = new Set(prev)
      keys.forEach((k) => next.add(k))
      return next
    })
  }, [here, groups])
  useEffect(() => {
    try {
      localStorage.setItem(OPEN_KEY, JSON.stringify([...open]))
    } catch { /* sem armazenamento: o menu só não lembra o que estava aberto */ }
  }, [open])

  const toggle = (key: string) =>
    setOpen((prev) => {
      const next = new Set(prev)
      if (next.has(key)) next.delete(key)
      else next.add(key)
      return next
    })

  const q = norm(query.trim())
  const shown = useMemo(() => {
    if (!q) return groups
    // A busca também acha as telas de configuração, que não ficam no menu.
    const cfg: NavGroup = { key: CONFIG_BUSCA, nome: 'Configurações', icone: 'settings', itens: cfgItems }
    return [...groups, cfg]
      .map((g) => ({ ...g, itens: norm(g.nome).includes(q) ? g.itens : g.itens.filter((it) => norm(it.nome).includes(q) || norm(it.grupo ?? '').includes(q)) }))
      .filter((g) => g.itens.length > 0)
  }, [groups, cfgItems, q])
  const isOpen = (key: string) => !!q || open.has(key)

  const link = (it: NavItem, depth = 0) => (
    <NavLink key={it.rota} to={it.rota} end={it.rota === '/' || isRoot(all, it)} className={'nav-link depth-' + depth} title={it.nome}>
      <Icon name={it.icone} size={depth ? 15 : 17} />
      <span className="nav-label">{it.nome}</span>
    </NavLink>
  )

  const subMenu = (e: Entry & { kind: 'sub' }) => {
    const active = here ? e.itens.includes(here) : false
    const o = isOpen(e.key)
    return (
      <div key={e.key} className={'nav-sub' + (o ? ' open' : '')}>
        <button className={'nav-sub-head' + (active ? ' has-active' : '')} onClick={() => toggle(e.key)} aria-expanded={o}>
          <span className="nav-label">{e.nome}</span>
          <ChevronDown size={14} className="chev" aria-hidden />
        </button>
        {o && <div className="nav-sub-items">{e.itens.map((it) => link(it, 2))}</div>}
      </div>
    )
  }

  return (
    <aside className="sidebar" aria-label="Navegação">
      <div className="brand">
        <NavLink to="/" className="brand-link" aria-label="New Life ERP: ir para o painel">
          <img src={logo} alt="New Life" className="brand-logo" />
          <img src={marca} alt="" className="brand-mark" />
        </NavLink>
        <span className="brand-tag">ERP</span>
        <button className="icon-btn mobile-only" aria-label="Fechar menu" onClick={onCloseMobile}>
          <X size={18} />
        </button>
      </div>
      <div className="nav-search">
        <Search size={15} aria-hidden />
        <input
          placeholder="Buscar no menu"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label="Buscar no menu"
          onKeyDown={(e) => e.key === 'Escape' && setQuery('')}
        />
      </div>
      <nav>
        {shown.map((g) => {
          // Categoria com uma tela só vira um link direto (ex.: Painel, FTTH).
          if (g.itens.length === 1 && !g.itens[0].grupo) {
            return <div key={g.key} className="nav-cat single">{link(g.itens[0])}</div>
          }
          const o = isOpen(g.key)
          const active = here ? g.itens.includes(here) : false
          return (
            <div key={g.key} className={'nav-cat' + (o ? ' open' : '') + (active ? ' has-active' : '')}>
              <button className="nav-cat-head" onClick={() => toggle(g.key)} aria-expanded={o} title={g.nome}>
                <Icon name={g.icone} />
                <span className="nav-label">{g.nome}</span>
                <ChevronDown size={15} className="chev" aria-hidden />
              </button>
              {o && (
                <div className="nav-cat-items">
                  {entries(g).map((e) => (e.kind === 'item' ? link(e.item, 1) : subMenu(e)))}
                </div>
              )}
              {/* Menu recolhido: as telas aparecem num painel ao lado do ícone. */}
              <div className="nav-flyout" role="menu" aria-label={g.nome}>
                <div className="nav-flyout-title">{g.nome}</div>
                {entries(g).map((e) =>
                  e.kind === 'item' ? (
                    link(e.item, 1)
                  ) : (
                    <div key={e.key} className="nav-flyout-group">
                      <div className="nav-flyout-sub">{e.nome}</div>
                      {e.itens.map((it) => link(it, 1))}
                    </div>
                  ),
                )}
              </div>
            </div>
          )
        })}
        {shown.length === 0 && <p className="nav-empty">Nada encontrado com “{query}”.</p>}
      </nav>
      {cfgItems.length > 0 && (
        <NavLink to={CONFIG_ROTA} className={'nav-link nav-config' + (inConfig ? ' active' : '')} title="Configurações">
          <Icon name="settings" size={17} />
          <span className="nav-label">Configurações</span>
        </NavLink>
      )}
      <button className="collapse-btn" onClick={onToggleCollapse} aria-label={collapsed ? 'Expandir menu' : 'Recolher menu'}>
        {collapsed ? <ChevronsRight size={16} /> : <ChevronsLeft size={16} />}
        <span className="nav-label">Recolher menu</span>
      </button>
    </aside>
  )
}

/** Caminho da tela atual para o topo: categoria › submenu › tela. */
export function breadcrumb(groups: NavGroup[], config: NavGroup[], path: string): string[] {
  if (path === CONFIG_ROTA) return ['Configurações']
  const all = groups.flatMap((g) => g.itens)
  const here = currentItem(all, path)
  const cfg = here ? undefined : currentItem(config.flatMap((g) => g.itens), path)
  if (cfg) {
    const g = config.find((x) => x.itens.includes(cfg))
    return ['Configurações', ...(g ? [g.nome] : []), cfg.nome]
  }
  if (!here) {
    const g = groups.find((x) => x.itens.some((i) => i.rota !== '/' && path.startsWith(i.rota)))
    return g ? [g.nome] : []
  }
  const g = groups.find((x) => x.itens.includes(here))
  if (!g || here.rota === '/') return [here.nome]
  const crumbs = g.itens.length > 1 ? [g.nome] : []
  if (here.grupo) crumbs.push(here.grupo)
  crumbs.push(here.nome)
  return crumbs
}
