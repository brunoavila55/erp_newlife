import { useEffect, useState } from 'react'
import { api } from '../../api'
import { Field, Modal } from '../../components/ui'
import { Chat, type Turn } from '../../components/Chat'
import { Markdown } from '../../components/Markdown'

interface Source { kind: string; id: number; title: string; contact: string | null }

function sourcesView(s: Source[]) {
  if (!s.length) return null
  return (
    <div className="chat-sources">
      <span className="muted small">Baseado em: {s.map((x) => x.title).join(', ')}</span>
      {s.filter((x) => x.contact).map((x) => <div key={x.kind + x.id} className="contact-card"><strong>Contato · {x.title}</strong><Markdown text={x.contact!} /></div>)}
    </div>
  )
}

/** Tira-dúvidas da tela de acesso (sem login). */
export function PublicHelp({ onClose }: { onClose: () => void }) {
  const [info, setInfo] = useState<{ available: boolean; reason?: string; sectors?: { id: number; name: string }[] } | null>(null)
  const [sector, setSector] = useState(0)
  useEffect(() => {
    api.get<typeof info>('/publico/tira-duvidas').then((i) => { setInfo(i); if (i?.sectors?.length === 1) setSector(i.sectors[0].id) }).catch(() => setInfo({ available: false }))
  }, [])
  const ask = async (msgs: Turn[]) => {
    const r = await api.post<{ answer: string; sources: Source[] }>('/publico/tira-duvidas', { mensagens: msgs, sector_id: sector })
    return { text: r.answer, extra: sourcesView(r.sources) }
  }
  return (
    <Modal wide title="Tira-dúvidas" onClose={onClose}>
      {!info ? <p className="muted">Carregando…</p> : !info.available ? (
        <p className="muted">{info.reason === 'cota' ? 'O tira-dúvidas atingiu o limite de hoje. Abra um ticket.' : 'O tira-dúvidas não está disponível agora. Abra um ticket.'}</p>
      ) : (
        <>
          {(info.sectors?.length ?? 0) > 1 && (
            <Field label="Sua dúvida é com qual setor?">
              <select value={sector} onChange={(e) => setSector(Number(e.target.value))}>
                <option value={0}>Escolha…</option>
                {info.sectors!.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
              </select>
            </Field>
          )}
          {sector > 0 && <Chat ask={ask} placeholder="Escreva sua dúvida" intro={<p className="muted">Pergunte sobre procedimentos, ramais e contatos. Se não resolver, abra um ticket.</p>} />}
        </>
      )}
    </Modal>
  )
}

/** O mesmo tira-dúvidas dentro do sistema (procedimentos do setor em vista). */
export function InternalHelp({ onClose }: { onClose: () => void }) {
  const ask = async (msgs: Turn[]) => {
    const r = await api.post<{ answer: string; sources: Source[] }>('/tira-duvidas', { mensagens: msgs })
    return { text: r.answer, extra: sourcesView(r.sources) }
  }
  return (
    <Modal wide title="Tira-dúvidas" onClose={onClose}>
      <Chat ask={ask} placeholder="Escreva sua dúvida" intro={<p className="muted">Respostas a partir dos procedimentos do setor e das páginas da wiki marcadas para isso.</p>} />
    </Modal>
  )
}
