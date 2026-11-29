import { useEffect, useMemo, useRef, useState } from 'react'
import { NavLink, Outlet, useLocation } from 'react-router-dom'
import { Bell, ChevronRight, LogOut, Menu, Monitor as MonitorIcon, Moon, Sun, User as UserIcon } from 'lucide-react'
import { getTheme, setTheme, type Theme } from '../theme'
import { api } from '../api'
import { useSession } from '../session'
import { ROLE_LABEL } from '../format'
import Sidebar, { breadcrumb, currentItem } from './Sidebar'
import { RadioButton } from './Radio'

const COLLAPSE_KEY = 'erp_lateral_recolhida'

export default function Layout() {
  const { ctx, user, logout, cidade, setCidade, setor, setSetor, offline, can } = useSession()
  const [unread, setUnread] = useState(0)
  const [collapsed, setCollapsed] = useState(localStorage.getItem(COLLAPSE_KEY) === '1')
  const [mobileOpen, setMobileOpen] = useState(false)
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

  if (!ctx || !user) return null
  const isAdmin = user.role === 'admin' || user.role === 'superadmin'
  const config = ctx.configuracoes ?? []
  const here = currentItem(allItems, loc.pathname) ?? currentItem(config.flatMap((g) => g.itens), loc.pathname)
  const crumbs = breadcrumb(ctx.navegacao, config, loc.pathname)
  const usesCity = allItems.some((it) => it.modulo === 'estoque')
  const cityName = ctx.cidades.find((c) => c.id === cidade)?.name ?? user.city_name
  const toggleCollapse = () => {
    localStorage.setItem(COLLAPSE_KEY, collapsed ? '0' : '1')
    setCollapsed(!collapsed)
  }

  return (
    <div className={'shell' + (collapsed ? ' collapsed' : '') + (mobileOpen ? ' mobile-open' : '')}>
      <Sidebar groups={ctx.navegacao} config={config} collapsed={collapsed} onToggleCollapse={toggleCollapse} onCloseMobile={() => setMobileOpen(false)} />
      <div className="sidebar-backdrop" onClick={() => setMobileOpen(false)} />

      <div className="main">
        <header className="topbar">
          <button className="icon-btn mobile-only" aria-label="Abrir menu" onClick={() => setMobileOpen(true)}>
            <Menu size={20} />
          </button>
          <nav className="topbar-title" aria-label="Você está em">
            {crumbs.map((c, i) => (
              <span key={i} className={i === crumbs.length - 1 ? 'crumb current' : 'crumb'}>
                {i > 0 && <ChevronRight size={14} aria-hidden />}
                {c}
              </span>
            ))}
          </nav>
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
