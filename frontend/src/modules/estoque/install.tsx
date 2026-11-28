import { useEffect, useState } from 'react'
import { Download, X } from 'lucide-react'

interface InstallEvent extends Event {
  prompt: () => Promise<void>
  userChoice: Promise<{ outcome: string }>
}

let deferred: InstallEvent | null = null
window.addEventListener('beforeinstallprompt', (e) => {
  e.preventDefault()
  deferred = e as InstallEvent
})

const DISMISS_KEY = 'erp_instalar_dispensado'
const standalone = () => window.matchMedia('(display-mode: standalone)').matches || (navigator as unknown as { standalone?: boolean }).standalone === true
const isIOS = () => /iphone|ipad|ipod/i.test(navigator.userAgent)

/** Convite para instalar o aplicativo no celular do técnico. */
export function InstallHint() {
  const [can, setCan] = useState(!!deferred)
  const [hidden, setHidden] = useState(standalone() || localStorage.getItem(DISMISS_KEY) === '1')
  useEffect(() => {
    const on = (e: Event) => {
      e.preventDefault()
      deferred = e as InstallEvent
      setCan(true)
    }
    window.addEventListener('beforeinstallprompt', on)
    return () => window.removeEventListener('beforeinstallprompt', on)
  }, [])
  if (hidden || (!can && !isIOS())) return null
  const dismiss = () => {
    localStorage.setItem(DISMISS_KEY, '1')
    setHidden(true)
  }
  return (
    <div className="install-hint">
      <Download size={18} />
      {can ? (
        <span>Instale o aplicativo para abrir a coleta direto da tela inicial, mesmo sem internet.</span>
      ) : (
        <span>No iPhone, toque em <strong>Compartilhar</strong> e depois em <strong>Adicionar à Tela de Início</strong> para instalar.</span>
      )}
      {can && (
        <button
          className="btn btn-sm btn-primary"
          onClick={async () => {
            await deferred?.prompt()
            deferred = null
            setCan(false)
            setHidden(true)
          }}
        >
          Instalar
        </button>
      )}
      <button className="icon-btn" aria-label="Dispensar" onClick={dismiss}><X size={16} /></button>
    </div>
  )
}
