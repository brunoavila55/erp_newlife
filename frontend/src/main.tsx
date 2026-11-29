import { lazy, StrictMode, Suspense, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, Route, Routes } from 'react-router-dom'
import { Loading } from './components/ui'
import { SessionProvider, useSession } from './session'
import Layout from './shell/Layout'
import Login from './shell/Login'
import { ForcedPassword } from './shell/Profile'
import Home from './shell/Home'
import './index.css'
import './theme'

const Profile = lazy(() => import('./shell/Profile'))
const Configuracoes = lazy(() => import('./shell/Configuracoes'))
const Pessoas = lazy(() => import('./modules/config/Pessoas'))
const Setores = lazy(() => import('./modules/config/Setores'))
const Cidades = lazy(() => import('./modules/config/Cidades'))
const Integracao = lazy(() => import('./modules/config/Integracao'))
const ComercialRoutes = lazy(() => import('./modules/comercial/routes'))
const EstoqueRoutes = lazy(() => import('./modules/estoque/routes'))
const Tarefas = lazy(() => import('./modules/workspace/Tarefas'))
const Tickets = lazy(() => import('./modules/workspace/Tickets'))
const Calendario = lazy(() => import('./modules/workspace/Calendario'))
const Plantao = lazy(() => import('./modules/workspace/Plantao'))
const TecnicosExternos = lazy(() => import('./modules/workspace/Tecnicos'))
const Links = lazy(() => import('./modules/workspace/Links'))
const Monitor = lazy(() => import('./modules/monitor/Monitor'))
const Pon = lazy(() => import('./modules/pon/Pon'))
const TV = lazy(() => import('./modules/tv/TV'))
const Rastreador = lazy(() => import('./modules/rastreador/Rastreador'))
const Wiki = lazy(() => import('./modules/wiki/Wiki'))
const Procedimentos = lazy(() => import('./modules/wiki/Procedimentos'))
const AssistenteERP = lazy(() => import('./modules/wiki/Assistente'))
const Notificacoes = lazy(() => import('./modules/rastreador/Notificacoes'))
const TvScreen = lazy(() => import('./modules/tv/TV').then((m) => ({ default: m.TvScreen })))

/** Libera a rota só se o módulo estiver ligado para a pessoa. */
function Mod({ m, children }: { m: string; children: ReactNode }) {
  const { can } = useSession()
  if (!can(m)) return <NotAvailable />
  return <Suspense fallback={<Loading />}>{children}</Suspense>
}

function NotAvailable() {
  return (
    <div className="card narrow">
      <h2>Página indisponível</h2>
      <p className="muted">Este módulo não está liberado para a sua conta ou para o seu setor. Se precisar dele, fale com o administrador.</p>
    </div>
  )
}

function AppRoutes() {
  const { user, loading } = useSession()
  // Tela de TV autorizada por chave: funciona sem login.
  const key = location.pathname === '/tv/tela' ? new URLSearchParams(location.search).get('chave') : null
  if (key) return <Suspense fallback={<Loading />}><TvScreen publicKey={key} /></Suspense>
  if (loading) return <Loading />
  if (!user) return <Login />
  if (user.must_change_password) return <ForcedPassword />
  return (
    <Routes>
      <Route path="tv/:view" element={<Mod m="tv"><TvScreen /></Mod>} />
      <Route element={<Layout />}>
        <Route index element={<Home />} />
        <Route path="perfil" element={<Suspense fallback={<Loading />}><Profile /></Suspense>} />
        <Route path="configuracoes" element={<Suspense fallback={<Loading />}><Configuracoes /></Suspense>} />
        <Route path="comercial/*" element={<Mod m="comercial"><ComercialRoutes /></Mod>} />
        <Route path="estoque/*" element={<Mod m="estoque"><EstoqueRoutes /></Mod>} />
        <Route path="tarefas" element={<Mod m="tarefas"><Tarefas /></Mod>} />
        <Route path="tarefas/:id" element={<Mod m="tarefas"><Tarefas /></Mod>} />
        <Route path="tickets" element={<Mod m="tickets"><Tickets /></Mod>} />
        <Route path="calendario" element={<Mod m="calendario"><Calendario /></Mod>} />
        <Route path="plantao" element={<Mod m="plantao"><Plantao /></Mod>} />
        <Route path="tecnicos" element={<Mod m="tecnicos"><TecnicosExternos /></Mod>} />
        <Route path="links" element={<Mod m="links"><Links /></Mod>} />
        <Route path="monitor" element={<Mod m="monitor"><Monitor /></Mod>} />
        <Route path="pon" element={<Mod m="pon"><Pon /></Mod>} />
        <Route path="tv" element={<Mod m="tv"><TV /></Mod>} />
        <Route path="wiki" element={<Mod m="wiki"><Wiki /></Mod>} />
        <Route path="wiki/:id" element={<Mod m="wiki"><Wiki /></Mod>} />
        <Route path="procedimentos" element={<Mod m="tira_duvidas"><Procedimentos /></Mod>} />
        <Route path="assistente-erp" element={<Mod m="assistente_erp"><AssistenteERP /></Mod>} />
        <Route path="rastreador" element={<Mod m="rastreador"><Rastreador /></Mod>} />
        <Route path="notificacoes" element={<Mod m="notificacoes"><Notificacoes /></Mod>} />
        <Route path="config/pessoas" element={<Mod m="pessoas"><Pessoas /></Mod>} />
        <Route path="config/setores" element={<Mod m="setores"><Setores /></Mod>} />
        <Route path="config/cidades" element={<Mod m="setores"><Cidades /></Mod>} />
        <Route path="config/integracao" element={<Mod m="integracoes"><Integracao /></Mod>} />
        <Route path="*" element={<NotAvailable />} />
      </Route>
    </Routes>
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <BrowserRouter>
      <SessionProvider>
        <AppRoutes />
      </SessionProvider>
    </BrowserRouter>
  </StrictMode>,
)
