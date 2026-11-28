import { Navigate, Route, Routes } from 'react-router-dom'
import { ComercialLayout } from './context'
import Dashboard from './Dashboard'
import QuotesList from './QuotesList'
import QuoteEditor from './QuoteEditor'
import QuoteView from './QuoteView'
import Sellers from './Sellers'
import SaleTypes from './SaleTypes'
import SaleTypeEdit from './SaleTypeEdit'
import Lines from './Lines'
import CustomerFields from './CustomerFields'
import Charges from './Charges'
import SettingsPage from './Settings'
import { isAdmin, useSession } from '../../session'

export default function ComercialRoutes() {
  const { user } = useSession()
  const admin = isAdmin(user)
  return (
    <Routes>
      <Route element={<ComercialLayout />}>
        <Route index element={<Navigate to="orcamentos" replace />} />
        <Route path="orcamentos" element={<QuotesList />} />
        <Route path="orcamentos/novo" element={<QuoteEditor />} />
        <Route path="orcamentos/:id" element={<QuoteView />} />
        <Route path="orcamentos/:id/editar" element={<QuoteEditor />} />
        <Route path="dashboard" element={<Dashboard />} />
        <Route path="vendedores" element={<Sellers />} />
        {admin && (
          <>
            <Route path="catalogo" element={<SaleTypes />} />
            <Route path="catalogo/:id" element={<SaleTypeEdit />} />
            <Route path="linhas" element={<Lines />} />
            <Route path="campos" element={<CustomerFields />} />
            <Route path="encargos" element={<Charges />} />
            <Route path="configuracoes" element={<SettingsPage />} />
          </>
        )}
      </Route>
    </Routes>
  )
}
