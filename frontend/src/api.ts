// Cliente da API. A sessão vive num cookie HttpOnly; toda escrita leva o
// cabeçalho X-ERP (defesa contra CSRF). A cidade em operação (admin) e o setor
// visualizado (superadmin) vão em X-Cidade / X-Setor.

export class ApiError extends Error {
  code: string
  status: number
  issues: string[]
  details: unknown
  constructor(message: string, code: string, status: number, issues: string[] = [], details?: unknown) {
    super(message)
    this.code = code
    this.status = status
    this.issues = issues
    this.details = details
  }
}

const scope: { cidade: number | null; setor: number | null } = { cidade: null, setor: null }
export const setScope = (s: Partial<typeof scope>) => Object.assign(scope, s)

type Listener = (code: 'nao_autenticado' | 'troca_de_senha') => void
let onAuthProblem: Listener = () => {}
export const setAuthListener = (l: Listener) => (onAuthProblem = l)

async function request(path: string, method: string, body?: unknown, extra?: RequestInit): Promise<Response> {
  const headers: Record<string, string> = { 'X-ERP': '1' }
  if (scope.cidade) headers['X-Cidade'] = String(scope.cidade)
  if (scope.setor) headers['X-Setor'] = String(scope.setor)
  const isForm = body instanceof FormData || body instanceof Blob
  if (body !== undefined && !isForm) headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch('/api' + path, {
      method,
      headers,
      credentials: 'same-origin',
      body: body === undefined ? undefined : isForm ? (body as BodyInit) : JSON.stringify(body),
      ...extra,
    })
  } catch {
    throw new ApiError('Sem conexão com o servidor. Verifique a internet e tente de novo.', 'offline', 0)
  }
  if (!res.ok) {
    let data: { erro?: { codigo: string; mensagem: string; detalhes?: unknown }; issues?: string[] } = {}
    try {
      data = await res.json()
    } catch {
      /* resposta sem JSON */
    }
    const code = data.erro?.codigo ?? 'erro'
    if (res.status === 401 && path !== '/auth/login') onAuthProblem('nao_autenticado')
    if (code === 'troca_de_senha') onAuthProblem('troca_de_senha')
    const fallback = res.status >= 500 ? 'O servidor teve um problema. Tente de novo em instantes.' : `Erro ${res.status}`
    throw new ApiError(data.erro?.mensagem ?? fallback, code, res.status, data.issues ?? [], data.erro?.detalhes)
  }
  return res
}

export const api = {
  get: async <T,>(path: string) => (await request(path, 'GET')).json() as Promise<T>,
  post: async <T,>(path: string, body?: unknown) => (await request(path, 'POST', body ?? {})).json() as Promise<T>,
  put: async <T,>(path: string, body: unknown) => (await request(path, 'PUT', body)).json() as Promise<T>,
  del: async <T,>(path: string) => (await request(path, 'DELETE')).json() as Promise<T>,
  raw: request,
  /** Abre um arquivo protegido (PDF, foto) numa aba nova. */
  async openFile(path: string) {
    const win = window.open('', '_blank')
    try {
      const blob = await (await request(path, 'GET')).blob()
      const url = URL.createObjectURL(blob)
      if (win) win.location.href = url
      else location.href = url
    } catch (e) {
      win?.close()
      throw e
    }
  },
  openPdf(quoteId: number) {
    return this.openFile(`/comercial/quotes/${quoteId}/pdf`)
  },
}

export const errMsg = (e: unknown) => (e instanceof Error ? e.message : 'Erro inesperado.')
