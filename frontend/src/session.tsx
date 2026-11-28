import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { api, ApiError, setAuthListener, setScope } from './api'
import type { Contexto, User } from './types'

interface SessionState {
  ctx: Contexto | null
  user: User | null
  loading: boolean
  /** Aberto com a sessão guardada, sem falar com o servidor. */
  offline: boolean
  /** Cidade em operação (estoque). Admin escolhe; os demais usam a própria. */
  cidade: number | null
  setCidade: (id: number | null) => void
  /** Setor visualizado (só superadmin troca). */
  setor: number | null
  setSetor: (id: number | null) => void
  login: (login: string, password: string) => Promise<void>
  logout: () => Promise<void>
  reload: () => Promise<void>
  /** O módulo está liberado para a pessoa? */
  can: (modulo: string) => boolean
  readOnly: (modulo: string) => boolean
}

const Ctx = createContext<SessionState>(null as unknown as SessionState)

const CIDADE_KEY = 'erp_cidade'
const SETOR_KEY = 'erp_setor'
// Última sessão autenticada: permite abrir a coleta sem internet por até 24 h.
const CTX_KEY = 'erp_contexto'
const OFFLINE_MAX_MS = 24 * 3600 * 1000

function cachedCtx(): Contexto | null {
  try {
    const raw = JSON.parse(localStorage.getItem(CTX_KEY) ?? 'null') as { at: number; ctx: Contexto } | null
    if (raw && Date.now() - raw.at < OFFLINE_MAX_MS) return raw.ctx
  } catch {
    /* cache inválido */
  }
  return null
}

const readNum = (k: string) => {
  const v = Number(localStorage.getItem(k))
  return Number.isFinite(v) && v > 0 ? v : null
}

export function SessionProvider({ children }: { children: ReactNode }) {
  const [ctx, setCtx] = useState<Contexto | null>(null)
  const [offline, setOffline] = useState(false)
  const [loading, setLoading] = useState(true)
  const [cidade, setCidadeState] = useState<number | null>(readNum(CIDADE_KEY))
  const [setor, setSetorState] = useState<number | null>(readNum(SETOR_KEY))

  const applyScope = useCallback((c: Contexto | null, cidadeEscolhida: number | null, setorEscolhido: number | null) => {
    const u = c?.user
    let cid = cidadeEscolhida
    if (u) {
      const isAdmin = u.role === 'admin' || u.role === 'superadmin'
      if (!isAdmin) cid = u.city_id
      else if (!cid || !c.cidades.some((x) => x.id === cid)) cid = u.city_id ?? c.cidades[0]?.id ?? null
    }
    const sid = u?.role === 'superadmin' ? setorEscolhido : null
    setScope({ cidade: cid, setor: sid })
    setCidadeState(cid)
    setSetorState(sid)
  }, [])

  const reload = useCallback(async () => {
    try {
      const c = await api.get<Contexto>('/contexto')
      setCtx(c)
      setOffline(false)
      localStorage.setItem(CTX_KEY, JSON.stringify({ at: Date.now(), ctx: c }))
      applyScope(c, readNum(CIDADE_KEY), readNum(SETOR_KEY))
    } catch (e) {
      const cached = e instanceof ApiError && e.code === 'offline' ? cachedCtx() : null
      if (cached) {
        setCtx(cached)
        setOffline(true)
        applyScope(cached, readNum(CIDADE_KEY), readNum(SETOR_KEY))
      } else {
        setCtx(null)
        if (!(e instanceof ApiError && e.code === 'offline')) localStorage.removeItem(CTX_KEY)
      }
    }
  }, [applyScope])

  useEffect(() => {
    setAuthListener((code) => {
      if (code === 'nao_autenticado') setCtx(null)
      else reload()
    })
    reload().finally(() => setLoading(false))
  }, [reload])

  const login = async (login: string, password: string) => {
    await api.post('/auth/login', { login, password })
    await reload()
  }

  const logout = async () => {
    await api.post('/auth/logout').catch(() => {})
    localStorage.removeItem(CTX_KEY)
    setCtx(null)
  }

  // Ao voltar a conexão, confirma a sessão no servidor.
  useEffect(() => {
    if (!offline) return
    const up = () => reload()
    window.addEventListener('online', up)
    return () => window.removeEventListener('online', up)
  }, [offline, reload])

  const setCidade = (id: number | null) => {
    if (id) localStorage.setItem(CIDADE_KEY, String(id))
    else localStorage.removeItem(CIDADE_KEY)
    applyScope(ctx, id, setor)
  }

  const setSetor = (id: number | null) => {
    if (id) localStorage.setItem(SETOR_KEY, String(id))
    else localStorage.removeItem(SETOR_KEY)
    applyScope(ctx, cidade, id)
  }

  const value = useMemo<SessionState>(
    () => ({
      ctx,
      user: ctx?.user ?? null,
      loading,
      offline,
      cidade,
      setCidade,
      setor,
      setSetor,
      login,
      logout,
      reload,
      can: (m) => !!ctx?.modulos[m]?.enabled,
      readOnly: (m) => !!ctx?.modulos[m]?.read_only && !(ctx.user.role === 'admin' || ctx.user.role === 'superadmin'),
    }),
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [ctx, loading, offline, cidade, setor],
  )
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>
}

export const useSession = () => useContext(Ctx)

export const isAdmin = (u: User | null) => u?.role === 'admin' || u?.role === 'superadmin'
export const isSuperadmin = (u: User | null) => u?.role === 'superadmin'
export const hasFn = (u: User | null, ...fns: string[]) => !!u && (isAdmin(u) || fns.some((f) => u.functions.includes(f)))
