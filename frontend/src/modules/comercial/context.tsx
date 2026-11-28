import { createContext, useCallback, useContext, useEffect, useState } from 'react'
import { Outlet } from 'react-router-dom'
import { api, errMsg } from '../../api'
import { Alert, Loading } from '../../components/ui'
import type { ComercialUser, Settings } from '../../types'

interface ComercialState {
  me: ComercialUser
  settings: Settings
  manager: boolean
  maxDiscount: number
  refreshSettings: () => Promise<void>
}

const Ctx = createContext<ComercialState>(null as unknown as ComercialState)

/** Carrega a permissão comercial da pessoa e as configurações do módulo. */
export function ComercialLayout() {
  const [me, setMe] = useState<ComercialUser | null>(null)
  const [settings, setSettings] = useState<Settings | null>(null)
  const [error, setError] = useState('')

  const refreshSettings = useCallback(async () => {
    setSettings(await api.get<Settings>('/comercial/settings'))
  }, [])

  useEffect(() => {
    Promise.all([api.get<ComercialUser>('/comercial/me'), api.get<Settings>('/comercial/settings')])
      .then(([u, s]) => {
        setMe(u)
        setSettings(s)
      })
      .catch((e) => setError(errMsg(e)))
  }, [])

  if (error) return <Alert>{error}</Alert>
  if (!me || !settings) return <Loading />
  const manager = me.role === 'admin' || me.role === 'superadmin' || me.functions.includes('gerente_comercial')
  const maxDiscount = manager ? 10000 : me.can_discount ? me.max_discount_bp : 0
  return (
    <Ctx.Provider value={{ me, settings, manager, maxDiscount, refreshSettings }}>
      <Outlet />
    </Ctx.Provider>
  )
}

export const useComercial = () => useContext(Ctx)
