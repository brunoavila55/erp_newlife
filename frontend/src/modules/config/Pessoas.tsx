import { useEffect, useMemo, useState } from 'react'
import { Copy, KeyRound, MessageCircle, Plus, Search } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader, Toggle } from '../../components/ui'
import { ROLE_LABEL } from '../../format'
import { isAdmin, isSuperadmin, useSession } from '../../session'
import type { Role, Sector, User } from '../../types'
import { formatPhone, generatePassword, suggestLogin, waLink } from '../../util'

interface Form {
  id?: number
  name: string
  login: string
  email: string
  role: Role
  sector_id: number
  city_id: number | null
  whatsapp: string
  functions: string[]
  active: boolean
  password: string
  must_change_password: boolean
}

interface Access {
  name: string
  login: string
  password: string
  whatsapp: string
  technician: boolean
}

export function accessMessage(a: Access) {
  const lines = [
    `Olá, ${a.name.split(' ')[0]}! Seu acesso ao ERP da New Life:`,
    '',
    `Endereço: ${location.origin}`,
    `Login: ${a.login}`,
    `Senha inicial: ${a.password}`,
    '',
    'No primeiro acesso o sistema pede para você criar a sua própria senha.',
  ]
  if (a.technician) {
    lines.push(
      '',
      'Para instalar o aplicativo no celular:',
      '• Android (Chrome): abra o endereço, entre e toque em “Instalar aplicativo”.',
      '• iPhone (Safari): toque em Compartilhar e depois em “Adicionar à Tela de Início”.',
    )
  }
  return lines.join('\n')
}

export function AccessCard({ access, onClose }: { access: Access; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const text = accessMessage(access)
  return (
    <Modal
      title="Acesso criado"
      onClose={onClose}
      footer={
        <>
          <button
            className="btn"
            onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true))}
          >
            <Copy size={15} /> {copied ? 'Copiado' : 'Copiar mensagem'}
          </button>
          {access.whatsapp && (
            <a className="btn btn-primary" href={waLink(access.whatsapp, text)} target="_blank" rel="noreferrer">
              <MessageCircle size={15} /> Enviar pelo WhatsApp
            </a>
          )}
        </>
      }
    >
      <p className="muted">Envie estes dados para a pessoa. A senha inicial não aparece de novo depois que você fechar esta janela.</p>
      <pre className="message-preview">{text}</pre>
    </Modal>
  )
}

const emptyForm = (u: User): Form => ({
  name: '',
  login: '',
  email: '',
  role: 'usuario',
  sector_id: u.sector_id,
  city_id: u.city_id,
  whatsapp: '',
  functions: [],
  active: true,
  password: generatePassword(),
  must_change_password: true,
})

export default function Pessoas() {
  const { ctx, user } = useSession()
  const [list, setList] = useState<User[] | null>(null)
  const [sectors, setSectors] = useState<Sector[]>([])
  const [error, setError] = useState('')
  const [form, setForm] = useState<Form | null>(null)
  const [loginTouched, setLoginTouched] = useState(false)
  const [formError, setFormError] = useState('')
  const [busy, setBusy] = useState(false)
  const [access, setAccess] = useState<Access | null>(null)
  const [reset, setReset] = useState<User | null>(null)
  const [q, setQ] = useState('')
  const [fn, setFn] = useState('')
  const [sectorFilter, setSectorFilter] = useState(0)
  const [showInactive, setShowInactive] = useState(false)

  const load = () => api.get<User[]>('/pessoas').then(setList).catch((e) => setError(errMsg(e)))
  useEffect(() => {
    load()
    if (isSuperadmin(user)) api.get<Sector[]>('/setores').then(setSectors).catch(() => {})
  }, [user])

  const filtered = useMemo(() => {
    if (!list) return []
    const n = (s: string) => s.normalize('NFD').replace(/\p{Diacritic}/gu, '').toLowerCase()
    const term = n(q.trim())
    return list.filter(
      (p) =>
        (showInactive || p.active) &&
        (!fn || p.functions.includes(fn)) &&
        (!sectorFilter || p.sector_id === sectorFilter) &&
        (!term || n(p.name).includes(term) || p.login.includes(term)),
    )
  }, [list, q, fn, sectorFilter, showInactive])

  if (!ctx || !user) return null
  const fnName = (k: string) => ctx.funcoes.find((f) => f.key === k)?.nome ?? k
  const superadmin = isSuperadmin(user)
  // Estoquista (sem ser admin) gerencia só os técnicos da própria cidade.
  const team = !isAdmin(user)

  const open = (p?: User) => {
    setFormError('')
    setLoginTouched(!!p)
    setForm(
      p
        ? {
            id: p.id, name: p.name, login: p.login, email: p.email, role: p.role, sector_id: p.sector_id, city_id: p.city_id,
            whatsapp: p.whatsapp ? formatPhone(p.whatsapp) : '', functions: p.functions, active: p.active, password: '', must_change_password: false,
          }
        : { ...emptyForm(user), ...(team ? { functions: ['tecnico_campo'], city_id: user.city_id } : {}) },
    )
  }

  const submit = async () => {
    if (!form) return
    setBusy(true)
    setFormError('')
    try {
      if (form.id) {
        await api.put(`/pessoas/${form.id}`, form)
      } else {
        await api.post('/pessoas', form)
        setAccess({
          name: form.name, login: form.login, password: form.password, whatsapp: form.whatsapp,
          technician: form.functions.includes('tecnico_campo'),
        })
      }
      setForm(null)
      load()
    } catch (e) {
      setFormError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }

  const remove = async () => {
    if (!form?.id) return
    if (!confirm(`Excluir a conta de ${form.name}? Se ela tiver histórico, o registro fica guardado e só o acesso é removido.`)) return
    setBusy(true)
    try {
      await api.del(`/pessoas/${form.id}`)
      setForm(null)
      load()
    } catch (e) {
      setFormError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }

  const needsCity = !!form && (form.functions.includes('tecnico_campo') || form.functions.includes('estoquista'))
  const isTech = !!form?.functions.includes('tecnico_campo')

  return (
    <>
      <PageHeader
        title={team ? 'Técnicos da cidade' : 'Pessoas'}
        subtitle={
          team
            ? `Técnicos de ${user.city_name}. Para mudar alguém de cidade ou de função, fale com o administrador.`
            : superadmin ? 'Todas as contas do ERP.' : `Contas do setor ${user.sector_name}.`
        }
        actions={
          <button className="btn btn-primary" onClick={() => open()}>
            <Plus size={16} /> {team ? 'Novo técnico' : 'Nova pessoa'}
          </button>
        }
      />
      <Alert>{error}</Alert>
      <div className="filters">
        <div className="search-input">
          <Search size={15} />
          <input placeholder="Buscar por nome ou login" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        {!team && <select value={fn} onChange={(e) => setFn(e.target.value)}>
          <option value="">Todas as funções</option>
          {ctx.funcoes.map((f) => <option key={f.key} value={f.key}>{f.nome}</option>)}
        </select>}
        {superadmin && (
          <select value={sectorFilter} onChange={(e) => setSectorFilter(Number(e.target.value))}>
            <option value={0}>Todos os setores</option>
            {sectors.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
          </select>
        )}
        <Toggle checked={showInactive} onChange={setShowInactive} label="Mostrar desativadas" />
      </div>

      {!list ? (
        <Loading />
      ) : filtered.length === 0 ? (
        <Empty>{list.length === 0 ? 'Nenhuma pessoa cadastrada ainda.' : 'Ninguém encontrado com esses filtros.'}</Empty>
      ) : (
        <div className="card flush">
          <table className="table clickable">
            <thead>
              <tr><th>Nome</th><th>Login</th><th>Papel</th>{superadmin && <th>Setor</th>}<th>Cidade</th><th>Funções</th><th /></tr>
            </thead>
            <tbody>
              {filtered.map((p) => (
                <tr key={p.id} onClick={() => open(p)}>
                  <td><strong>{p.name}</strong></td>
                  <td className="muted">{p.login}</td>
                  <td>{ROLE_LABEL[p.role]}</td>
                  {superadmin && <td>{p.sector_name}</td>}
                  <td>{p.city_name || <span className="muted">—</span>}</td>
                  <td>{p.functions.length ? p.functions.map(fnName).join(', ') : <span className="muted">—</span>}</td>
                  <td className="num">
                    {!p.active && <Badge kind="muted">Desativada</Badge>}
                    {p.must_change_password && p.active && <Badge kind="warn">Senha inicial</Badge>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal
          title={form.id ? (team ? 'Editar técnico' : 'Editar pessoa') : team ? 'Novo técnico' : 'Nova pessoa'}
          onClose={() => setForm(null)}
          wide
          footer={
            <>
              {form.id && form.id !== user.id && !team && (
                <button className="btn btn-danger-ghost" onClick={remove} disabled={busy}>Excluir</button>
              )}
              <span className="spacer" />
              <button className="btn" onClick={() => setForm(null)}>Cancelar</button>
              <button className="btn btn-primary" onClick={submit} disabled={busy}>
                {busy ? 'Salvando…' : form.id ? 'Salvar' : 'Criar acesso'}
              </button>
            </>
          }
        >
          <Alert>{formError}</Alert>
          <div className="form-grid">
            <Field label="Nome completo">
              <input
                value={form.name}
                autoFocus
                onChange={(e) => {
                  const name = e.target.value
                  setForm({ ...form, name, login: loginTouched ? form.login : suggestLogin(name) })
                }}
              />
            </Field>
            <Field label="Login" hint="Sugerido a partir do nome. Pode alterar.">
              <input
                value={form.login}
                autoCapitalize="none"
                spellCheck={false}
                onChange={(e) => {
                  setLoginTouched(true)
                  setForm({ ...form, login: e.target.value.toLowerCase() })
                }}
              />
            </Field>
            {!team && <Field label="Papel" hint="Admin gerencia as pessoas e os cadastros do próprio setor.">
              <select value={form.role} onChange={(e) => setForm({ ...form, role: e.target.value as Role })} disabled={form.id === user.id}>
                <option value="usuario">Usuário</option>
                <option value="admin">Admin do setor</option>
                {superadmin && <option value="superadmin">Superadmin (todos os setores)</option>}
              </select>
            </Field>}
            {team ? null : superadmin ? (
              <Field label="Setor">
                <select value={form.sector_id} onChange={(e) => setForm({ ...form, sector_id: Number(e.target.value) })}>
                  {sectors.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
                </select>
              </Field>
            ) : (
              <Field label="Setor"><input value={user.sector_name} disabled /></Field>
            )}
          </div>

          {!team && <><h3>Funções</h3>
          <p className="muted small">As funções liberam telas dentro dos módulos. Admin já enxerga tudo do setor.</p>
          <div className="check-grid">
            {ctx.funcoes.map((f) => (
              <label key={f.key} className="check">
                <input
                  type="checkbox"
                  checked={form.functions.includes(f.key)}
                  onChange={(e) =>
                    setForm({ ...form, functions: e.target.checked ? [...form.functions, f.key] : form.functions.filter((x) => x !== f.key) })
                  }
                />
                {f.nome}
              </label>
            ))}
          </div></>}

          <div className="form-grid">
            {!team && <Field label={needsCity ? 'Cidade (obrigatória)' : 'Cidade'} hint="Técnicos e estoquistas operam o estoque desta cidade.">
              <select value={form.city_id ?? ''} onChange={(e) => setForm({ ...form, city_id: e.target.value ? Number(e.target.value) : null })}>
                <option value="">—</option>
                {ctx.cidades.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
              </select>
            </Field>}
            <Field label={isTech ? 'WhatsApp (obrigatório)' : 'WhatsApp'} hint={isTech ? 'Os comprovantes de entrega vão para este número.' : undefined}>
              <input inputMode="tel" placeholder="(55) 99999-0000" value={form.whatsapp} onChange={(e) => setForm({ ...form, whatsapp: formatPhone(e.target.value) })} />
            </Field>
            <Field label="E-mail (opcional)">
              <input type="email" value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} />
            </Field>
            {!form.id && (
              <Field label="Senha inicial" hint="Gerada agora. Você poderá copiar e enviar depois de criar.">
                <div className="input-action">
                  <input value={form.password} onChange={(e) => setForm({ ...form, password: e.target.value })} spellCheck={false} />
                  <button type="button" className="link" onClick={() => setForm({ ...form, password: generatePassword() })}>Gerar outra</button>
                </div>
              </Field>
            )}
          </div>
          {!form.id && (
            <Toggle
              checked={form.must_change_password}
              onChange={(v) => setForm({ ...form, must_change_password: v })}
              label="Pedir para criar uma senha própria no primeiro acesso"
            />
          )}
          {form.id && (
            <div className="row-between">
              <Toggle checked={form.active} disabled={form.id === user.id} onChange={(v) => setForm({ ...form, active: v })} label={form.active ? 'Conta ativa' : 'Conta desativada'} />
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  const p = list?.find((x) => x.id === form.id)
                  if (p) setReset(p)
                }}
              >
                <KeyRound size={14} /> Redefinir senha
              </button>
            </div>
          )}
        </Modal>
      )}

      {reset && (
        <ResetPassword
          person={reset}
          onClose={() => setReset(null)}
          onDone={(password) => {
            setAccess({
              name: reset.name, login: reset.login, password, whatsapp: reset.whatsapp ? formatPhone(reset.whatsapp) : '',
              technician: reset.functions.includes('tecnico_campo'),
            })
            setReset(null)
            setForm(null)
            load()
          }}
        />
      )}
      {access && <AccessCard access={access} onClose={() => setAccess(null)} />}
    </>
  )
}

function ResetPassword({ person, onClose, onDone }: { person: User; onClose: () => void; onDone: (password: string) => void }) {
  const [password, setPassword] = useState(generatePassword())
  const [must, setMust] = useState(true)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <Modal
      title={`Redefinir senha de ${person.name}`}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button
            className="btn btn-primary"
            disabled={busy}
            onClick={async () => {
              setBusy(true)
              try {
                await api.post(`/pessoas/${person.id}/senha`, { password, must_change_password: must })
                onDone(password)
              } catch (e) {
                setError(errMsg(e))
              } finally {
                setBusy(false)
              }
            }}
          >
            Redefinir
          </button>
        </>
      }
    >
      <Alert>{error}</Alert>
      <p className="muted">As sessões abertas da pessoa serão encerradas.</p>
      <Field label="Nova senha">
        <div className="input-action">
          <input value={password} onChange={(e) => setPassword(e.target.value)} spellCheck={false} />
          <button type="button" className="link" onClick={() => setPassword(generatePassword())}>Gerar outra</button>
        </div>
      </Field>
      <Toggle checked={must} onChange={setMust} label="Pedir para criar uma senha própria no próximo acesso" />
    </Modal>
  )
}
