import { useCallback, useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { AlertTriangle, HelpCircle, Info, Megaphone, OctagonAlert, Plus } from 'lucide-react'
import { InternalHelp } from '../modules/wiki/TiraDuvidas'
import { api, errMsg } from '../api'
import { Alert, Badge, Field, Modal } from '../components/ui'
import { useSession } from '../session'
import { dateTime } from '../util'
import { isoToLocal, localToISO, PRIORITY, type Task, type Ticket } from '../modules/workspace/shared'
import { Icon } from './icons'

interface Notice {
  id: number
  title: string
  message: string
  level: 'info' | 'atencao' | 'critico'
  expires_at: string | null
  created_name: string
  created_at: string
  can_edit: boolean
}

interface Shift {
  id: number
  name: string
  kind: string
  city: string
  period: 'manha' | 'tarde' | null
}

interface Dash {
  notices?: Notice[]
  tasks?: { items: Task[]; open: number; overdue: number }
  tickets?: { items: Ticket[]; open: number }
  agenda?: { key: string; title: string; starts_at: string; all_day: boolean }[]
  oncall?: { today: Shift[]; is_internal_day: boolean }
  techs_inside?: number
  stock?: { with_me?: number; photos_pending?: number; batches_waiting?: number; photos_to_review?: number }
  sales?: { drafts: number; sent: number }
}

const LEVEL = {
  critico: { icon: OctagonAlert, cls: 'notice-critico', label: 'Crítico' },
  atencao: { icon: AlertTriangle, cls: 'notice-atencao', label: 'Atenção' },
  info: { icon: Info, cls: 'notice-info', label: 'Informativo' },
}

/** Painel: o que pede atenção primeiro, depois os atalhos. */
export default function Home() {
  const { ctx, user, can, readOnly } = useSession()
  const [d, setD] = useState<Dash | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState<Partial<Notice> | null>(null)
  const [help, setHelp] = useState(false)
  const load = useCallback(() => {
    api.get<Dash>('/painel').then(setD).catch((e) => setError(errMsg(e)))
  }, [])
  useEffect(() => {
    load()
    const t = setInterval(load, 60000)
    return () => clearInterval(t)
  }, [load])
  if (!ctx || !user) return null
  const hour = new Date().getHours()
  const greet = hour < 12 ? 'Bom dia' : hour < 18 ? 'Boa tarde' : 'Boa noite'
  const groups = ctx.navegacao.map((g) => ({ ...g, itens: g.itens.filter((i) => i.rota !== '/') })).filter((g) => g.itens.length)
  const time = (iso: string) => new Date(iso).toLocaleTimeString('pt-BR', { hour: '2-digit', minute: '2-digit' })
  const st = d?.stock

  return (
    <>
      <div className="page-header home-hero">
        <div>
          <h1>{greet}, {user.name.split(' ')[0]}</h1>
          <p className="muted">{user.sector_name}{user.city_name ? ` · ${user.city_name}` : ''} · {new Date().toLocaleDateString('pt-BR', { weekday: 'long', day: 'numeric', month: 'long' })}</p>
        </div>
        <span className="actions">
          <button className="btn" onClick={() => setHelp(true)}><HelpCircle size={16} /> Tira-dúvidas</button>
          {can('avisos') && !readOnly('avisos') && <button className="btn" onClick={() => setNotice({ level: 'info' })}><Megaphone size={16} /> Novo aviso</button>}
        </span>
      </div>
      <Alert>{error}</Alert>

      {d?.notices && d.notices.length > 0 && (
        <div className="notices">
          {d.notices.map((n) => {
            const L = LEVEL[n.level]
            return (
              <div key={n.id} className={'notice ' + L.cls}>
                <L.icon size={18} />
                <div>
                  <strong>{n.title}</strong>
                  {n.message && <p className="pre">{n.message}</p>}
                  <span className="small muted">{n.created_name} · {dateTime(n.created_at)}{n.expires_at ? ` · até ${dateTime(n.expires_at)}` : ''}</span>
                </div>
                {n.can_edit && <button className="link small" onClick={() => setNotice(n)}>editar</button>}
              </div>
            )
          })}
        </div>
      )}

      {d && (
        <div className="dash-grid">
          {d.tasks && (
            <div className="card">
              <div className="card-head"><h2>Minhas tarefas</h2><Link to="/tarefas" className="small">ver todas</Link></div>
              <p className="dash-number">{d.tasks.open} <span>aberta(s){d.tasks.overdue > 0 && <> · <span className="danger-text">{d.tasks.overdue} atrasada(s)</span></>}</span></p>
              <ul className="plain-list">
                {d.tasks.items.map((t) => (
                  <li key={t.id}><Link to={`/tarefas/${t.id}`}>{t.title}</Link> <Badge kind={PRIORITY[t.priority][1]}>{PRIORITY[t.priority][0]}</Badge>{t.due_at && <span className="muted small">{dateTime(t.due_at)}</span>}</li>
                ))}
              </ul>
            </div>
          )}
          {d.tickets && (
            <div className={'card' + (d.tickets.open ? ' attention-card' : '')}>
              <div className="card-head"><h2>Tickets aguardando</h2><Link to="/tickets" className="small">abrir</Link></div>
              <p className="dash-number">{d.tickets.open}</p>
              <ul className="plain-list">
                {d.tickets.items.map((t) => <li key={t.id}><span className="muted small">#{t.number}</span> {t.title} <span className="muted small">— {t.requester_name}</span></li>)}
              </ul>
            </div>
          )}
          {d.oncall && (
            <div className="card">
              <div className="card-head"><h2>Plantão hoje</h2><Link to="/plantao" className="small">escala</Link></div>
              {d.oncall.today.length === 0 ? <p className="muted">Ninguém escalado hoje.</p> : (
                <ul className="plain-list">
                  {d.oncall.today.map((s) => (
                    <li key={s.id}><strong>{s.name}</strong> <span className="muted small">{s.kind === 'interno' ? `interno · ${s.period === 'manha' ? 'manhã' : 'tarde'}` : `${s.kind} · ${s.city}`}</span></li>
                  ))}
                </ul>
              )}
            </div>
          )}
          {d.agenda && (
            <div className="card">
              <div className="card-head"><h2>Agenda (7 dias)</h2><Link to="/calendario" className="small">calendário</Link></div>
              {d.agenda.length === 0 ? <p className="muted">Nada marcado.</p> : (
                <ul className="plain-list">
                  {d.agenda.map((e) => (
                    <li key={e.key}><span className="muted small">{new Date(e.starts_at).toLocaleDateString('pt-BR', { weekday: 'short', day: '2-digit' })}{!e.all_day && ` ${time(e.starts_at)}`}</span> {e.title}</li>
                  ))}
                </ul>
              )}
            </div>
          )}
          {d.techs_inside !== undefined && (
            <Link to="/tecnicos" className="card dash-link"><h2>Técnicos aqui agora</h2><p className="dash-number">{d.techs_inside}</p></Link>
          )}
          {st && (st.with_me !== undefined || st.batches_waiting !== undefined || st.photos_to_review !== undefined) && (
            <div className="card">
              <h2>Estoque</h2>
              <ul className="plain-list">
                {st.with_me !== undefined && <li><Link to="/estoque/comigo">{st.with_me} item(ns) com você</Link>{st.photos_pending ? <span className="muted small"> · {st.photos_pending} foto(s) sem identificação</span> : null}</li>}
                {st.batches_waiting !== undefined && <li><Link to="/estoque/lotes">{st.batches_waiting} lote(s) para conferir</Link></li>}
                {st.photos_to_review !== undefined && <li><Link to="/estoque/revisao">{st.photos_to_review} foto(s) para revisar</Link></li>}
              </ul>
            </div>
          )}
          {d.sales && (
            <div className="card">
              <div className="card-head"><h2>Orçamentos</h2><Link to="/comercial/orcamentos/novo" className="small"><Plus size={12} /> novo</Link></div>
              <ul className="plain-list">
                <li><Link to="/comercial/orcamentos">{d.sales.sent} enviado(s) aguardando resposta</Link></li>
                <li className="muted">{d.sales.drafts} rascunho(s)</li>
              </ul>
            </div>
          )}
        </div>
      )}

      {groups.length === 0 && (
        <div className="card"><p>Sua conta ainda não tem módulos liberados. Peça ao administrador do setor para marcar as suas funções.</p></div>
      )}
      {groups.map((g) => (
        <section key={g.key} className="home-group">
          <h3><Icon name={g.icone} size={14} /> {g.nome}</h3>
          <div className="tile-grid">
            {g.itens.map((it) => (
              <Link key={it.rota} to={it.rota} className="tile"><Icon name={it.icone} size={20} /><span>{it.nome}</span></Link>
            ))}
          </div>
        </section>
      ))}
      {help && <InternalHelp onClose={() => setHelp(false)} />}
      {notice && <NoticeForm n={notice} onClose={() => setNotice(null)} onSaved={() => { setNotice(null); load() }} />}
    </>
  )
}

function NoticeForm({ n, onClose, onSaved }: { n: Partial<Notice>; onClose: () => void; onSaved: () => void }) {
  const [f, setF] = useState({ title: n.title ?? '', message: n.message ?? '', level: n.level ?? 'info', expires: isoToLocal(n.expires_at ?? null) })
  const [error, setError] = useState('')
  const save = () => {
    const body = { title: f.title, message: f.message, level: f.level, expires_at: localToISO(f.expires) }
    return (n.id ? api.put(`/avisos/${n.id}`, body) : api.post('/avisos', body)).then(onSaved).catch((e) => setError(errMsg(e)))
  }
  return (
    <Modal title={n.id ? 'Editar aviso' : 'Novo aviso'} onClose={onClose}
      footer={
        <>
          {n.id && <button className="btn btn-danger-ghost" onClick={() => confirm('Excluir este aviso?') && api.del(`/avisos/${n.id}`).then(onSaved).catch((e) => setError(errMsg(e)))}>Excluir</button>}
          <span className="spacer" />
          <button className="btn" onClick={onClose}>Cancelar</button>
          <button className="btn btn-primary" onClick={save}>Publicar</button>
        </>
      }>
      <Alert>{error}</Alert>
      <Field label="Título"><input value={f.title} autoFocus onChange={(e) => setF({ ...f, title: e.target.value })} /></Field>
      <Field label="Mensagem"><textarea rows={3} value={f.message} onChange={(e) => setF({ ...f, message: e.target.value })} /></Field>
      <div className="form-grid">
        <Field label="Nível">
          <select value={f.level} onChange={(e) => setF({ ...f, level: e.target.value as Notice['level'] })}>
            <option value="info">Informativo</option>
            <option value="atencao">Atenção</option>
            <option value="critico">Crítico</option>
          </select>
        </Field>
        <Field label="Some sozinho em (opcional)"><input type="datetime-local" value={f.expires} onChange={(e) => setF({ ...f, expires: e.target.value })} /></Field>
      </div>
    </Modal>
  )
}
