import { useState } from 'react'
import { api, errMsg } from '../api'
import { Alert, Field, PageHeader } from '../components/ui'
import { ROLE_LABEL } from '../format'
import { useSession } from '../session'

export function PasswordForm({ forced, onDone }: { forced?: boolean; onDone?: () => void }) {
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [msg, setMsg] = useState<{ kind: 'error' | 'success'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)
  const mismatch = confirm !== '' && confirm !== next
  return (
    <form
      className="card narrow"
      onSubmit={async (e) => {
        e.preventDefault()
        if (next !== confirm) return
        setBusy(true)
        try {
          await api.post('/auth/senha', { current, new: next })
          setMsg({ kind: 'success', text: 'Senha alterada. As outras sessões abertas foram encerradas.' })
          setCurrent('')
          setNext('')
          setConfirm('')
          onDone?.()
        } catch (err) {
          setMsg({ kind: 'error', text: errMsg(err) })
        } finally {
          setBusy(false)
        }
      }}
    >
      <h2>{forced ? 'Crie a sua senha' : 'Trocar senha'}</h2>
      {forced && <p className="muted">Por segurança, troque a senha inicial antes de usar o sistema. Use pelo menos 8 caracteres.</p>}
      {msg && <Alert kind={msg.kind}>{msg.text}</Alert>}
      <Field label={forced ? 'Senha inicial' : 'Senha atual'}>
        <input type="password" autoComplete="current-password" value={current} onChange={(e) => setCurrent(e.target.value)} required />
      </Field>
      <Field label="Nova senha" hint="Mínimo de 8 caracteres">
        <input type="password" autoComplete="new-password" value={next} onChange={(e) => setNext(e.target.value)} minLength={8} required />
      </Field>
      <Field label="Repita a nova senha" error={mismatch ? 'As senhas não conferem.' : undefined}>
        <input type="password" autoComplete="new-password" value={confirm} onChange={(e) => setConfirm(e.target.value)} required />
      </Field>
      <button className="btn btn-primary" disabled={busy || mismatch}>
        {busy ? 'Salvando…' : 'Salvar senha'}
      </button>
    </form>
  )
}

export function ForcedPassword() {
  const { reload, logout, user } = useSession()
  return (
    <div className="login">
      <div className="login-stack">
        <div className="login-brand">
          <strong>Olá, {user?.name.split(' ')[0]}</strong>
          <span>Falta só um passo</span>
        </div>
        <PasswordForm forced onDone={() => reload()} />
        <button className="link" onClick={() => logout()}>Sair</button>
      </div>
    </div>
  )
}

export default function Profile() {
  const { user, ctx } = useSession()
  if (!user || !ctx) return null
  const fnNames = user.functions.map((f) => ctx.funcoes.find((x) => x.key === f)?.nome ?? f)
  return (
    <>
      <PageHeader title="Meu perfil" />
      <div className="card narrow">
        <dl className="kv">
          <dt>Nome</dt><dd>{user.name}</dd>
          <dt>Login</dt><dd>{user.login}</dd>
          <dt>Papel</dt><dd>{ROLE_LABEL[user.role]}</dd>
          <dt>Setor</dt><dd>{user.sector_name}</dd>
          <dt>Cidade</dt><dd>{user.city_name || '—'}</dd>
          <dt>Funções</dt><dd>{fnNames.length ? fnNames.join(', ') : '—'}</dd>
        </dl>
      </div>
      <PasswordForm />
    </>
  )
}
