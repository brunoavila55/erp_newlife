import { useEffect, useMemo, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { Bell, ChevronsLeft, ChevronsRight, LogOut, Menu, Monitor as MonitorIcon, Moon, Search, Sun, User as UserIcon, X } from 'lucide-react'
import { getTheme, setTheme, type Theme } from '../theme'
import { api } from '../api'
import { useSession } from '../session'
import { ROLE_LABEL } from '../format'
import { Icon } from './icons'
import { RadioButton } from './Radio'
import type { NavItem } from '../types'

const COLLAPSE_KEY = 'erp_lateral_recolhida'

const norm = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()

/** Encontra o item do menu que corresponde à rota atual (o prefixo mais longo). */
function currentItem(items: NavItem[], path: string) {
  let best: NavItem | undefined
  for (const it of items) {
    // A raiz de um módulo (ex.: /estoque, que tem /estoque/lotes abaixo) só vale na rota exata.
    const isRoot = items.some((o) => o.rota !== it.rota && o.rota.startsWith(it.rota + '/'))
    const match = it.rota === '/' || isRoot ? path === it.rota : path === it.rota || path.startsWith(it.rota + '/')
    if (match && (!best || it.rota.length > best.rota.length)) best = it
  }
  return best
}

export default function Layout() {
  const { ctx, user, logout, cidade, setCidade, setor, setSetor, offline, can } = useSession()
  const [unread, setUnread] = useState(0)
  const [collapsed, setCollapsed] = useState(localStorage.getItem(COLLAPSE_KEY) === '1')
  const [mobileOpen, setMobileOpen] = useState(false)
  const [query, setQuery] = useState('')
  const [menuOpen, setMenuOpen] = useState(false)
  const loc = useLocation()
  const menuRef = useRef<HTMLDivElement>(null)

  useEffect(() => setMobileOpen(false), [loc.pathname])
  // Sino: chegadas e saídas nos POPs ainda não vistas (módulo Notificações).
  const bell = can('notificacoes')
  useEffect(() => {
    if (!bell) return
    const load = () => api.get<{ unread: number }>('/notificacoes/nao-lidas').then((r) => setUnread(r.unread)).catch(() => {})
    load()
    const t = setInterval(load, 60000)
    window.addEventListener('erp:notificacoes', load)
    return () => { clearInterval(t); window.removeEventListener('erp:notificacoes', load) }
  }, [bell])
  useEffect(() => {
    const close = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) setMenuOpen(false)
    }
    document.addEventListener('mousedown', close)
    return () => document.removeEventListener('mousedown', close)
  }, [])

  const allItems = useMemo(() => ctx?.navegacao.flatMap((g) => g.itens) ?? [], [ctx])
  const groups = useMemo(() => {
    if (!ctx) return []
    const q = norm(query.trim())
    if (!q) return ctx.navegacao
    return ctx.navegacao
      .map((g) => ({ ...g, itens: g.itens.filter((it) => norm(it.nome).includes(q) || norm(g.nome).includes(q)) }))
      .filter((g) => g.itens.length > 0)
  }, [ctx, query])

  if (!ctx || !user) return null
  const isAdmin = user.role === 'admin' || user.role === 'superadmin'
  const here = currentItem(allItems, loc.pathname)
  // Subpáginas fora do menu (ex.: uma conferência) mostram o nome da categoria.
  const group = ctx.navegacao.find((g) => g.itens.some((i) => i.rota !== '/' && loc.pathname.startsWith(i.rota)))
  const usesCity = allItems.some((it) => it.modulo === 'estoque')
  const cityName = ctx.cidades.find((c) => c.id === cidade)?.name ?? user.city_name
  const toggleCollapse = () => {
    localStorage.setItem(COLLAPSE_KEY, collapsed ? '0' : '1')
    setCollapsed(!collapsed)
  }

  return (
    <div className={'shell' + (collapsed ? ' collapsed' : '') + (mobileOpen ? ' mobile-open' : '')}>
      <aside className="sidebar" aria-label="Navegação">
        <div className="brand">
          <span className="brand-mark">NL</span>
          <span className="brand-text">
            <strong>New Life</strong>
            <span>ERP</span>
          </span>
          <button className="icon-btn mobile-only" aria-label="Fechar menu" onClick={() => setMobileOpen(false)}>
            <X size={18} />
          </button>
        </div>
        <div className="nav-search">
          <Search size={15} aria-hidden />
          <input
            placeholder="Buscar módulo"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            aria-label="Buscar módulo"
            onKeyDown={(e) => e.key === 'Escape' && setQuery('')}
          />
        </div>
        <nav>
          {groups.map((g) => (
            <div key={g.key} className="nav-group">
              <div className="nav-section">{g.nome}</div>
              {g.itens.map((it) => (
                <NavLink key={it.rota} to={it.rota} end={it.rota === '/' || allItems.some((o) => o.rota !== it.rota && o.rota.startsWith(it.rota + '/'))} title={it.nome}>
                  <Icon name={it.icone} />
                  <span className="nav-label">{it.nome}</span>
                </NavLink>
              ))}
            </div>
          ))}
          {groups.length === 0 && <p className="nav-empty">Nenhum módulo encontrado.</p>}
        </nav>
        <button className="collapse-btn" onClick={toggleCollapse} aria-label={collapsed ? 'Expandir menu' : 'Recolher menu'}>
          {collapsed ? <ChevronsRight size={16} /> : <ChevronsLeft size={16} />}
          <span className="nav-label">Recolher menu</span>
        </button>
      </aside>
      <div className="sidebar-backdrop" onClick={() => setMobileOpen(false)} />

      <div className="main">
        <header className="topbar">
          <button className="icon-btn mobile-only" aria-label="Abrir menu" onClick={() => setMobileOpen(true)}>
            <Menu size={20} />
          </button>
          <div className="topbar-title">{here?.nome ?? group?.nome ?? ''}</div>
          <div className="topbar-actions">
            {user.role === 'superadmin' && ctx.setores.length > 1 && (
              <label className="scope-pill" title="Setor cujos dados você está vendo">
                <span>Setor</span>
                <select value={setor ?? ''} onChange={(e) => setSetor(e.target.value ? Number(e.target.value) : null)}>
                  <option value="">{user.sector_name} (meu)</option>
                  {ctx.setores
                    .filter((s) => s.id !== user.sector_id)
                    .map((s) => (
                      <option key={s.id} value={s.id}>{s.name}</option>
                    ))}
                </select>
              </label>
            )}
            {usesCity && (isAdmin ? (
              <label className="scope-pill city" title="Cidade em que você está operando o estoque">
                <span>Cidade</span>
                <select value={cidade ?? ''} onChange={(e) => setCidade(Number(e.target.value))}>
                  {ctx.cidades.map((c) => (
                    <option key={c.id} value={c.id}>{c.name}</option>
                  ))}
                </select>
              </label>
            ) : cityName ? (
              <span className="scope-pill city static" title="Sua cidade">
                <span>Cidade</span>
                <strong>{cityName}</strong>
              </span>
            ) : null)}
            {can('radio') && <RadioButton />}
            {bell && (
              <NavLink to="/notificacoes" className="icon-btn bell" aria-label={`Notificações${unread ? ` (${unread} novas)` : ''}`}>
                <Bell size={19} />
                {unread > 0 && <span className="bell-count">{unread > 99 ? '99+' : unread}</span>}
              </NavLink>
            )}
            <div className="profile-menu" ref={menuRef}>
              <button className="profile-btn" onClick={() => setMenuOpen(!menuOpen)} aria-expanded={menuOpen}>
                <span className="avatar">{initials(user.name)}</span>
                <span className="profile-name">{user.name.split(' ')[0]}</span>
              </button>
              {menuOpen && (
                <div className="dropdown" role="menu">
                  <div className="dropdown-head">
                    <strong>{user.name}</strong>
                    <span>{ROLE_LABEL[user.role]} · {user.sector_name}</span>
                  </div>
                  <NavLink to="/perfil" onClick={() => setMenuOpen(false)} role="menuitem">
                    <UserIcon size={15} /> Meu perfil e senha
                  </NavLink>
                  <ThemePicker />
                  <button onClick={() => logout()} role="menuitem">
                    <LogOut size={15} /> Sair
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>
        {offline && <div className="readonly-banner">Sem conexão com o servidor. Você pode continuar fotografando na coleta; o resto volta quando a internet voltar.</div>}
        {here?.read_only && (
          <div className="readonly-banner">Este módulo está em modo somente leitura para o seu setor.</div>
        )}
        <main className="content">
          <Outlet />
        </main>
      </div>
    </div>
  )
}

function initials(name: string) {
  const parts = name.trim().split(/\s+/)
  return ((parts[0]?.[0] ?? '') + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase()
}

function ThemePicker() {
  const [t, setT] = useState<Theme>(getTheme())
  const pick = (v: Theme) => {
    setTheme(v)
    setT(v)
  }
  const opts: [Theme, typeof Sun, string][] = [['claro', Sun, 'Claro'], ['escuro', Moon, 'Escuro'], ['sistema', MonitorIcon, 'Sistema']]
  return (
    <div className="theme-picker" role="group" aria-label="Tema">
      {opts.map(([v, I, label]) => (
        <button key={v} className={t === v ? 'on' : ''} onClick={() => pick(v)} aria-pressed={t === v} title={label}><I size={14} /> {label}</button>
      ))}
    </div>
  )
}
