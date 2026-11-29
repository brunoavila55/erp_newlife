export type CustomerType = 'pf' | 'pj'
export type Audience = 'ambos' | 'pf' | 'pj'
export type ProductKind = 'line' | 'quantity' | 'single' | 'multi' | 'boolean'
export type QuoteStatus = 'rascunho' | 'enviado' | 'aprovado' | 'perdido'

export type Role = 'superadmin' | 'admin' | 'usuario'

export interface User {
  id: number
  login: string
  name: string
  email: string
  role: Role
  sector_id: number
  sector_name: string
  city_id: number | null
  city_name: string
  whatsapp: string
  functions: string[]
  active: boolean
  must_change_password: boolean
  created_at: string
}

/** Pessoa vista pelo comercial, com a permissão de desconto. */
export interface ComercialUser extends User {
  can_discount: boolean
  max_discount_bp: number
}

export interface Seller {
  id: number
  name: string
  login: string
  functions: string[]
  can_discount: boolean
  max_discount_bp: number
}

export interface City {
  id: number
  name: string
  abbreviation?: string
  active: boolean
  position: number
}

export interface ModuleConfig {
  key: string
  enabled: boolean
  read_only: boolean
  data_scope: string
}

export interface NavItem {
  rota: string
  nome: string
  icone: string
  papel: Role
  funcoes?: string[]
  modulo: string
  read_only: boolean
  /** Submenu dentro da categoria. */
  grupo?: string
  /** Tela de cadastro ou ajuste: fica em Configurações, fora do menu lateral. */
  config?: boolean
  /** Frase curta do cartão em Configurações. */
  ajuda?: string
}

export interface NavGroup {
  key: string
  nome: string
  icone: string
  itens: NavItem[]
}

export interface Funcao {
  key: string
  nome: string
  modulo: string
}

export interface Contexto {
  user: User
  navegacao: NavGroup[]
  /** Telas de configuração que a pessoa alcança, por categoria. */
  configuracoes: NavGroup[]
  modulos: Record<string, ModuleConfig>
  cidades: City[]
  setores: { id: number; name: string }[]
  funcoes: Funcao[]
}

export interface Sector {
  id: number
  name: string
  accepts_tickets: boolean
  receives_plans: boolean
  people: number
  modules: ModuleConfig[]
}

export interface ModuleDef {
  key: string
  nome: string
  descricao: string
  categoria: string
  papel: Role
  escopos: string[]
  pronto: boolean
  fixo: boolean
}

export interface Settings {
  company_name: string
  company_doc: string
  company_address: string
  /** Endereço do cabeçalho da proposta por cidade (chave: id da cidade). */
  company_addresses: Record<string, string>
  company_phone: string
  company_email: string
  quote_validity_days: number
  line_reservation_days: number
  prorata_enabled: boolean
  pdf_enabled: boolean
  pdf_footer: string
  due_days: number[]
}

export interface CustomerField {
  id: number
  customer_type: CustomerType
  field_key: string
  label: string
  field_type: string
  options: string[]
  required: boolean
  position: number
  active: boolean
}

export interface Prices {
  pf_monthly: number
  pj_monthly: number
  pf_once: number
  pj_once: number
}

/** Custo interno por unidade, em centavos. Zerado para quem não é gerente/admin. */
export interface Cost {
  monthly: number
  once: number
}

export interface ProductOption {
  id: number
  name: string
  prices: Prices
  costs: Cost
  mk_code: string
  position: number
  active: boolean
}

export interface Product {
  id: number
  sale_type_id: number
  name: string
  description: string
  kind: ProductKind
  customer_type: Audience
  required: boolean
  min_qty: number
  max_qty: number
  included_qty: number
  prices: Prices
  costs: Cost
  mk_code: string
  position: number
  active: boolean
  options: ProductOption[]
}

export interface SaleType {
  id: number
  name: string
  description: string
  active: boolean
  fidelity_months: number | null
  fidelity_penalty_cents: number | null
  fidelity_notes: string
  mk_code: string
  position: number
  products: Product[]
}

export interface Charge {
  id: number
  name: string
  kind: 'percent' | 'fixed'
  base: 'monthly' | 'once'
  value: number
  customer_type: Audience
  sale_type_id: number | null
  position: number
  active: boolean
}

export interface PhoneLine {
  id: number
  number: string
  area: string
  notes: string
  status: 'disponivel' | 'reservado' | 'vendido' | 'inativo'
  quote_id: number | null
  quote_code?: string | null
  seller_name?: string | null
  reserved_until: string | null
}

export interface Selection {
  product_id: number
  qty: number
  option_ids: number[]
  line_ids: number[]
  checked: boolean
}

export interface CalcItem {
  product_id: number
  option_id?: number
  name: string
  detail?: string
  qty: number
  billable_qty: number
  unit_monthly: number
  unit_once: number
  monthly: number
  once: number
  cost_monthly?: number
  cost_once?: number
}

/** Custo x receita; só vem para gerente e admin. */
export interface CalcCost {
  monthly: number
  once: number
  revenue_monthly: number
  revenue_once: number
  margin_monthly: number
  margin_bp: number
}

export interface Calc {
  customer_type: CustomerType
  items: CalcItem[]
  subtotal_monthly: number
  subtotal_once: number
  discount_bp: number
  discount_cents: number
  charges: { name: string; kind: string; base: string; value: number; amount: number }[]
  total_monthly: number
  total_once: number
  prorata?: { days: number; first_due_date: string; amount: number }
  first_invoice: number
  fidelity?: { months: number; penalty_cents?: number; notes?: string }
  issues: { product_id?: number; message: string }[]
  line_ids: number[]
  cost?: CalcCost
}

export interface QuoteSummary {
  id: number
  code: string
  status: QuoteStatus
  seller_id: number
  seller_name: string
  sale_type_id: number
  sale_type_name: string
  customer_type: CustomerType
  customer_name: string
  customer_doc: string
  discount_bp: number
  total_monthly: number
  total_once: number
  first_invoice: number
  created_at: string
  updated_at: string
  sent_at: string | null
  closed_at: string | null
  valid_until: string | null
  activation_date: string | null
  due_day: number | null
  notes: string
  lost_reason: string
}

export interface QuoteDetail extends QuoteSummary {
  customer_data: Record<string, string>
  selections: Selection[]
  calc: Calc
  lines: PhoneLine[]
  erp: { status: string; attempts: number; last_error: string; external_ref: string; created_at: string; processed_at: string | null }[]
  can_edit: boolean
}
