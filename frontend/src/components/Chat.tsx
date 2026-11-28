import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Send } from 'lucide-react'
import { errMsg } from '../api'
import { Markdown } from './Markdown'

export interface Turn {
  papel: 'usuario' | 'assistente'
  texto: string
  extra?: ReactNode
}

/**
 * Conversa com a IA. O histórico fica só na tela: cada pergunta envia a
 * conversa toda e nada é gravado no servidor.
 */
export function Chat({ ask, placeholder, intro }: { ask: (msgs: Turn[]) => Promise<{ text: string; extra?: ReactNode }>; placeholder: string; intro: ReactNode }) {
  const [msgs, setMsgs] = useState<Turn[]>([])
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const end = useRef<HTMLDivElement>(null)
  useEffect(() => end.current?.scrollIntoView({ behavior: 'smooth' }), [msgs, busy])
  const send = async () => {
    const q = text.trim()
    if (!q || busy) return
    const next: Turn[] = [...msgs, { papel: 'usuario', texto: q }]
    setMsgs(next)
    setText('')
    setBusy(true)
    setError('')
    try {
      const r = await ask(next.map(({ papel, texto }) => ({ papel, texto })))
      setMsgs([...next, { papel: 'assistente', texto: r.text, extra: r.extra }])
    } catch (e) {
      setError(errMsg(e))
      setMsgs(msgs)
      setText(q)
    } finally {
      setBusy(false)
    }
  }
  return (
    <div className="chat">
      <div className="chat-log">
        {msgs.length === 0 && <div className="chat-intro">{intro}</div>}
        {msgs.map((m, i) => (
          <div key={i} className={'chat-msg ' + m.papel}>
            {m.papel === 'assistente' ? <Markdown text={m.texto} /> : <p className="pre">{m.texto}</p>}
            {m.extra}
          </div>
        ))}
        {busy && <div className="chat-msg assistente typing"><span /><span /><span /></div>}
        <div ref={end} />
      </div>
      {error && <div className="alert alert-error">{error}</div>}
      <form className="chat-form" onSubmit={(e) => { e.preventDefault(); send() }}>
        <textarea rows={2} value={text} maxLength={1000} placeholder={placeholder} onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => { if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); send() } }} />
        <button className="btn btn-primary" disabled={busy || !text.trim()} aria-label="Enviar"><Send size={16} /></button>
      </form>
      {msgs.length > 0 && <button className="link small muted" onClick={() => setMsgs([])}>Começar outra conversa</button>}
    </div>
  )
}
