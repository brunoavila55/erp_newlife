import { useState } from 'react'
import { errMsg } from '../api'
import { Alert, Field } from '../components/ui'
import { useSession } from '../session'
import { PublicTools } from './Publico'
import logo from '../assets/brand/logo-branca.png'

export default function Login() {
  const { login } = useSession()
  const [user, setUser] = useState('')
  const [password, setPassword] = useState('')
  const [show, setShow] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  return (
    <div className="login login-split">
      <section className="login-hero">
        <img src={logo} alt="New Life" className="login-logo" />
        <div className="login-hero-text">
          <h1>Você merece viver o novo.</h1>
          <p>Orçamentos, estoque, rede e equipe da New Life Fibra num lugar só.</p>
        </div>
        <span className="login-foot">New Life ERP</span>
      </section>
      <section className="login-side">
      <form
        className="card login-card"
        onSubmit={async (e) => {
          e.preventDefault()
          setBusy(true)
          setError('')
          try {
            await login(user.trim().toLowerCase(), password)
          } catch (err) {
            setError(errMsg(err))
            setPassword('')
          } finally {
            setBusy(false)
          }
        }}
      >
        <div className="login-brand">
          <strong>Entrar</strong>
          <span>Use o seu login e a senha do ERP.</span>
        </div>
        <Alert>{error}</Alert>
        <Field label="Login" hint="Exemplo: maria.souza">
          <input
            autoComplete="username"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            value={user}
            onChange={(e) => setUser(e.target.value)}
            required
            autoFocus
          />
        </Field>
        <Field label="Senha">
          <div className="input-action">
            <input
              type={show ? 'text' : 'password'}
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              required
            />
            <button type="button" className="link" onClick={() => setShow(!show)}>
              {show ? 'Ocultar' : 'Mostrar'}
            </button>
          </div>
        </Field>
        <button className="btn btn-primary btn-block" disabled={busy}>
          {busy ? 'Entrando…' : 'Entrar'}
        </button>
        <p className="muted small center">Esqueceu a senha? Peça ao administrador do seu setor para redefinir.</p>
      </form>
      <PublicTools />
      </section>
    </div>
  )
}
