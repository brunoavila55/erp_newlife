import { useEffect, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import { api, errMsg } from '../../api'
import { Alert, PageHeader } from '../../components/ui'
import { Chat, type Turn } from '../../components/Chat'
import { isAdmin, useSession } from '../../session'
import { dateTime } from '../../util'

interface Status { configured: boolean; import_enabled: boolean; pages: number; images: number; state: string; message: string; success_at: string | null; next_at: string | null }
interface Source { title: string; section: string; url: string; images: { url: string; name: string; description: string }[] }

/** Consulta à documentação do MK (Confluence), com fontes e capturas de tela. */
export default function Assistente() {
  const { user } = useSession()
  const [st, setSt] = useState<Status | null>(null)
  const [msg, setMsg] = useState('')
  const load = () => api.get<Status>('/assistente-erp/status').then(setSt).catch(() => {})
  useEffect(() => {
    load()
  }, [])
  const ask = async (msgs: Turn[]) => {
    const r = await api.post<{ answer: string; sources: Source[] }>('/assistente-erp/perguntar', { mensagens: msgs })
    return {
      text: r.answer,
      extra: r.sources.length > 0 && (
        <div className="chat-sources">
          {r.sources.map((s, i) => (
            <div key={i}>
              <a href={s.url} target="_blank" rel="noreferrer">[{i + 1}] {s.title}{s.section ? ` · ${s.section}` : ''}</a>
              {s.images.length > 0 && (
                <div className="photo-strip">{s.images.map((img) => <a key={img.url} href={img.url} target="_blank" rel="noreferrer" title={img.description}><img className="thumb-lg" src={img.url} alt={img.name} /></a>)}</div>
              )}
            </div>
          ))}
        </div>
      ),
    }
  }
  return (
    <>
      <PageHeader title="Assistente ERP" subtitle="Pergunte sobre telas e rotinas do MK. A resposta usa só a documentação importada do Confluence e cita as fontes." />
      {st && !st.configured && <Alert kind="info">O assistente ainda não foi configurado no servidor (Confluence e Workers AI).</Alert>}
      {st && st.configured && (
        <p className="muted small">
          {st.pages} página(s) e {st.images} imagem(ns) importadas{st.success_at ? `, atualizado em ${dateTime(st.success_at)}` : ''}.
          {st.state === 'executando' && ' Importação em andamento.'}{st.state === 'erro' && ` Última importação falhou: ${st.message}`}
          {isAdmin(user) && st.import_enabled && (
            <> <button className="link" onClick={() => api.post<{ message: string }>('/assistente-erp/sincronizar').then((r) => { setMsg(r.message); load() }).catch((e) => setMsg(errMsg(e)))}><RefreshCw size={12} /> importar agora</button></>
          )}
          {msg && <> · {msg}</>}
        </p>
      )}
      <Chat ask={ask} placeholder="Ex.: como cadastrar um plano de internet no MK?" intro={<p className="muted">Faça uma pergunta sobre o ERP MK. Use o nome da tela, do campo ou da rotina para resultados melhores.</p>} />
    </>
  )
}
