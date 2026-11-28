import { Navigate, Route, Routes } from 'react-router-dom'
import { hasFn, isAdmin, useSession } from '../../session'
import Coleta from './Coleta'
import Comigo from './Comigo'
import Visao from './Visao'
import Lotes from './Lotes'
import Conferencia from './Conferencia'
import Tecnicos, { TecnicoDetalhe } from './Tecnicos'
import Chips from './Chips'
import Remessas, { NovaRemessa, RemessaDetalhe } from './Remessas'
import Materiais from './Materiais'
import Revisao, { RevisaoDetalhe } from './Revisao'
import Rastrear, { ItemDetalhe } from './Rastrear'
import Pessoas from '../config/Pessoas'

export default function EstoqueRoutes() {
  const { user } = useSession()
  const clerk = hasFn(user, 'estoquista')
  const tech = user?.functions.includes('tecnico_campo') ?? false
  return (
    <Routes>
      {/* Técnico sem função de estoquista cai direto na coleta. */}
      <Route index element={clerk ? <Visao /> : <Navigate to="coleta" replace />} />
      {(tech || isAdmin(user)) && (
        <>
          <Route path="coleta" element={<Coleta />} />
          <Route path="comigo" element={<Comigo />} />
        </>
      )}
      {clerk && (
        <>
          <Route path="lotes" element={<Lotes />} />
          <Route path="conferencias/:id" element={<Conferencia />} />
          <Route path="tecnicos" element={<Tecnicos />} />
          <Route path="tecnicos/:id" element={<TecnicoDetalhe />} />
          <Route path="chips" element={<Chips />} />
          <Route path="remessas" element={<Remessas />} />
          <Route path="remessas/nova" element={<NovaRemessa />} />
          <Route path="remessas/:id" element={<RemessaDetalhe />} />
          <Route path="materiais" element={<Materiais />} />
          <Route path="rastrear" element={<Rastrear />} />
          <Route path="equipe" element={isAdmin(user) ? <Navigate to="/config/pessoas" replace /> : <Pessoas />} />
          <Route path="itens/:id" element={<ItemDetalhe />} />
        </>
      )}
      {isAdmin(user) && (
        <>
          <Route path="revisao" element={<Revisao />} />
          <Route path="revisao/:id" element={<RevisaoDetalhe />} />
        </>
      )}
      <Route path="*" element={<Navigate to="/estoque" replace />} />
    </Routes>
  )
}
