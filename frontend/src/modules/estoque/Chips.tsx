import { useEffect, useState } from 'react'
import { Copy, MessageCircle, Search, Upload, X } from 'lucide-react'
import { api, ApiError, errMsg } from '../../api'
import { Alert, Badge, Empty, Field, Loading, Modal, PageHeader } from '../../components/ui'
import { useSession } from '../../session'
import { dateTime, waLink } from '../../util'
import { beep, newKey, ScanInput, useTechnicians, type Item } from './shared'
import { readSimSheet, sheetErrorMessage, type SimSheet } from './xlsx'

type Tab = 'estoque' | 'entregar' | 'importar' | 'historico'

export default function Chips() {
  const [tab, setTab] = useState<Tab>('estoque')
  return (
    <>
      <PageHeader title="Chips MVNO" subtitle="Estoque da cidade, entrega e devolução por bipe do ICCID." />
      <div className="segmented tabs">
        <button className={tab === 'estoque' ? 'on' : ''} onClick={() => setTab('estoque')}>Estoque</button>
        <button className={tab === 'entregar' ? 'on' : ''} onClick={() => setTab('entregar')}>Entregar / devolver</button>
        <button className={tab === 'importar' ? 'on' : ''} onClick={() => setTab('importar')}>Importar planilha</button>
        <button className={tab === 'historico' ? 'on' : ''} onClick={() => setTab('historico')}>Entregas</button>
      </div>
      {tab === 'estoque' && <Stock />}
      {tab === 'entregar' && <Transfer />}
      {tab === 'importar' && <Import onDone={() => setTab('estoque')} />}
      {tab === 'historico' && <History />}
    </>
  )
}

function Stock() {
  const { cidade } = useSession()
  const [where, setWhere] = useState('')
  const [q, setQ] = useState('')
  const [data, setData] = useState<{ items: Item[]; in_stock: number; with_tech: number } | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    const t = setTimeout(() => {
      api.get<{ items: Item[]; in_stock: number; with_tech: number }>(`/estoque/chips?onde=${where}&q=${encodeURIComponent(q)}`)
        .then(setData).catch((e) => setError(errMsg(e)))
    }, 200)
    return () => clearTimeout(t)
  }, [where, q, cidade])
  return (
    <>
      <Alert>{error}</Alert>
      {data && (
        <div className="action-row">
          <div className="action-card"><strong>{data.in_stock}</strong><span>no estoque</span></div>
          <div className="action-card"><strong>{data.with_tech}</strong><span>com técnicos</span></div>
        </div>
      )}
      <div className="filters">
        <div className="search-input">
          <Search size={15} />
          <input placeholder="ICCID ou assinante" value={q} onChange={(e) => setQ(e.target.value)} />
        </div>
        <select value={where} onChange={(e) => setWhere(e.target.value)}>
          <option value="">Todos</option>
          <option value="estoque">No estoque</option>
          <option value="tecnicos">Com técnicos</option>
          <option value="transito">Em trânsito</option>
        </select>
      </div>
      {!data ? <Loading /> : data.items.length === 0 ? <Empty>Nenhum chip. Importe a planilha da operadora na aba “Importar planilha”.</Empty> : (
        <div className="card flush">
          <table className="table">
            <thead><tr><th>ICCID</th><th>Onde está</th><th>Status na operadora</th><th>Assinante</th><th>Desde</th></tr></thead>
            <tbody>
              {data.items.map((c) => (
                <tr key={c.id}>
                  <td className="mono">{c.iccid}</td>
                  <td>{c.holder_label}</td>
                  <td>{c.operator_status || <span className="muted">—</span>}</td>
                  <td>{c.subscriber || <span className="muted">—</span>}</td>
                  <td>{dateTime(c.holder_since)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {data.items.length >= 500 && <p className="pad muted small">Mostrando os 500 mais recentes. Use a busca para encontrar outros.</p>}
        </div>
      )}
    </>
  )
}

interface Receipt {
  kind: 'ENTREGA' | 'DEVOLUCAO'
  technician: string
  whatsapp: string
  iccids: string[]
  city: string
  at: string
}

function receiptText(r: Receipt) {
  return [
    `*${r.kind === 'ENTREGA' ? 'Entrega' : 'Devolução'} de chips — New Life*`,
    `Técnico: ${r.technician}`,
    `${dateTime(r.at)} · ${r.city}`,
    '',
    `*${r.iccids.length} chip(s):*`,
    ...r.iccids.map((i) => `• ${i}`),
  ].join('\n')
}

function Transfer() {
  const { cidade, ctx } = useSession()
  const { technicians } = useTechnicians(cidade)
  const [kind, setKind] = useState<'ENTREGA' | 'DEVOLUCAO'>('ENTREGA')
  const [tech, setTech] = useState(0)
  const [list, setList] = useState<Item[]>([])
  const [bad, setBad] = useState<Record<number, string>>({})
  const [message, setMessage] = useState<{ ok: boolean; text: string } | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<Receipt | null>(null)
  const [key, setKey] = useState(newKey())
  const technician = technicians.find((t) => t.id === tech)

  const reset = () => {
    setList([])
    setBad({})
    setMessage(null)
    setKey(newKey())
  }

  const scan = async (code: string) => {
    if (!tech) {
      beep('error')
      setMessage({ ok: false, text: 'Escolha o técnico antes de bipar.' })
      return
    }
    const res = await api.post<{ ok: boolean; message?: string; item?: Item }>('/estoque/chips/conferir', { code, kind, technician_id: tech })
      .catch((e) => ({ ok: false, message: errMsg(e) } as { ok: boolean; message?: string; item?: Item }))
    if (!res.ok || !res.item) {
      beep('error')
      setMessage({ ok: false, text: `${code}: ${res.message}` })
      return
    }
    if (list.some((x) => x.id === res.item!.id)) {
      beep('warn')
      setMessage({ ok: false, text: `${res.item.iccid} já está na lista.` })
      return
    }
    beep('ok')
    setList([res.item, ...list])
    setMessage({ ok: true, text: `${res.item.iccid} adicionado.` })
  }

  const confirm = async () => {
    if (!technician || list.length === 0) return
    setBusy(true)
    setError('')
    try {
      await api.post('/estoque/chips/transferir', { kind, technician_id: tech, item_ids: list.map((x) => x.id), client_key: key })
      setDone({
        kind, technician: technician.name, whatsapp: technician.whatsapp, iccids: list.map((x) => x.iccid),
        city: ctx?.cidades.find((c) => c.id === cidade)?.name ?? '', at: new Date().toISOString(),
      })
      reset()
    } catch (e) {
      if (e instanceof ApiError && Array.isArray(e.details)) {
        const map: Record<number, string> = {}
        for (const d of e.details as { item_id: number; message: string }[]) map[d.item_id] = d.message
        setBad(map)
      }
      setError(errMsg(e))
    } finally {
      setBusy(false)
    }
  }

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.ctrlKey && e.key === 'Enter') {
        e.preventDefault()
        confirm()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  return (
    <>
      <div className="card">
        <div className="form-grid">
          <Field label="Operação">
            <div className="segmented full">
              <button className={kind === 'ENTREGA' ? 'on' : ''} onClick={() => { setKind('ENTREGA'); reset() }}>Entregar ao técnico</button>
              <button className={kind === 'DEVOLUCAO' ? 'on' : ''} onClick={() => { setKind('DEVOLUCAO'); reset() }}>Devolução ao estoque</button>
            </div>
          </Field>
          <Field label="Técnico">
            <select value={tech} onChange={(e) => { setTech(Number(e.target.value)); reset() }}>
              <option value={0}>Escolha…</option>
              {technicians.filter((t) => t.active).map((t) => <option key={t.id} value={t.id}>{t.name} ({t.sims} chip(s) com ele)</option>)}
            </select>
          </Field>
        </div>
        <ScanInput onScan={scan} disabled={!tech} label="Bipe o ICCID de cada chip" placeholder={tech ? 'Bipe o ICCID' : 'Escolha o técnico primeiro'} />
        {message && <div className={'scan-result small-result tone-' + (message.ok ? 'ok' : 'error')}>{message.text}</div>}
      </div>
      <Alert>{error}</Alert>
      {list.length > 0 && (
        <div className="card flush">
          <div className="card-head pad-h">
            <h2>{list.length} chip(s) na lista</h2>
            <button className="btn btn-primary" onClick={confirm} disabled={busy}>
              {kind === 'ENTREGA' ? 'Entregar' : 'Receber'}: {list.length} chip(s) {kind === 'ENTREGA' ? 'para' : 'de'} {technician?.name.split(' ')[0]} <kbd>Ctrl+Enter</kbd>
            </button>
          </div>
          <ul className="desk-list">
            {list.map((c) => (
              <li key={c.id} className={bad[c.id] ? 'bad' : ''}>
                <span className="mono">{c.iccid}</span>
                {bad[c.id] && <span className="danger-text small">{bad[c.id]}</span>}
                <button className="icon-btn" aria-label="Remover" onClick={() => setList(list.filter((x) => x.id !== c.id))}><X size={15} /></button>
              </li>
            ))}
          </ul>
        </div>
      )}
      {done && <TransferReceipt r={done} onClose={() => setDone(null)} />}
    </>
  )
}

function TransferReceipt({ r, onClose }: { r: Receipt; onClose: () => void }) {
  const [copied, setCopied] = useState(false)
  const text = receiptText(r)
  return (
    <Modal
      title={r.kind === 'ENTREGA' ? 'Entrega registrada' : 'Devolução registrada'}
      onClose={onClose}
      footer={
        <>
          <button className="btn" onClick={() => navigator.clipboard.writeText(text).then(() => setCopied(true))}><Copy size={15} /> {copied ? 'Copiado' : 'Copiar'}</button>
          {r.whatsapp && <a className="btn btn-primary" href={waLink(r.whatsapp, text)} target="_blank" rel="noreferrer"><MessageCircle size={15} /> Enviar pelo WhatsApp</a>}
        </>
      }
    >
      <pre className="message-preview">{text}</pre>
    </Modal>
  )
}

interface Summary {
  novos: number
  atualizados: number
  sem_mudanca: number
  recusados: { line: number; iccid: string; reason: string }[]
  cidade: string
}

function Import({ onDone }: { onDone: () => void }) {
  const [sheet, setSheet] = useState<SimSheet | null>(null)
  const [fileName, setFileName] = useState('')
  const [preview, setPreview] = useState<Summary | null>(null)
  const [result, setResult] = useState<Summary | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [key] = useState(newKey())

  const rows = () =>
    sheet!.rows.map((r) => ({
      line: r.row, iccid: r.iccid, status: r.operator_status ?? '', subscriber: r.subscriber ?? '', carrier: r.carrier ?? '', mvno_display: r.mvno_display ?? '',
    }))

  const read = async (file?: File) => {
    if (!file) return
    setError('')
    setPreview(null)
    setResult(null)
    setBusy(true)
    try {
      const s = await readSimSheet(file)
      setSheet(s)
      setFileName(file.name)
      const p = await api.post<Summary>('/estoque/chips/importar', {
        file_name: file.name, dry_run: true,
        rows: s.rows.map((r) => ({ line: r.row, iccid: r.iccid, status: r.operator_status ?? '', subscriber: r.subscriber ?? '', carrier: r.carrier ?? '', mvno_display: r.mvno_display ?? '' })),
      })
      setPreview(p)
    } catch (e) {
      setError(e instanceof ApiError ? e.message : sheetErrorMessage(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <>
      <div className="card">
        <p>Escolha o <strong>.xlsx</strong> exportado do portal da operadora. O sistema lê a coluna <strong>Número</strong> (ICCID) e, quando existem, <strong>Status</strong>, <strong>Assinante</strong>, <strong>Rede</strong> e <strong>Display MVNO</strong>. Nada é gravado antes da sua confirmação.</p>
        <label className="btn btn-primary file-btn">
          <Upload size={16} /> {busy ? 'Lendo…' : 'Escolher planilha'}
          <input type="file" accept=".xlsx" hidden onChange={(e) => { read(e.target.files?.[0]); e.target.value = '' }} />
        </label>
      </div>
      <Alert>{error}</Alert>
      {sheet && sheet.numericIccids.length > 0 && (
        <Alert kind="warning">
          Nas linhas {sheet.numericIccids.slice(0, 10).join(', ')} o ICCID foi salvo como número e perdeu dígitos. No Excel, formate a coluna como texto e exporte de novo.
        </Alert>
      )}
      {preview && !result && (
        <div className="card">
          <h2>Prévia de {fileName}</h2>
          <div className="action-row">
            <div className="action-card"><strong>{preview.novos}</strong><span>chip(s) novo(s) entram no estoque de {preview.cidade}</span></div>
            <div className="action-card"><strong>{preview.atualizados}</strong><span>com dados atualizados</span></div>
            <div className="action-card"><strong>{preview.sem_mudanca}</strong><span>sem mudança</span></div>
            <div className={'action-card' + (preview.recusados.length ? ' attention' : '')}><strong>{preview.recusados.length}</strong><span>linha(s) recusada(s)</span></div>
          </div>
          {preview.recusados.length > 0 && <RejectedTable rows={preview.recusados} />}
          <p className="muted small">Reimportar só atualiza status e assinante. Quem está com o chip não muda.</p>
          <button
            className="btn btn-primary"
            disabled={busy || preview.novos + preview.atualizados === 0}
            onClick={async () => {
              setBusy(true)
              try {
                setResult(await api.post<Summary>('/estoque/chips/importar', { file_name: fileName, rows: rows(), client_key: key }))
              } catch (e) {
                setError(errMsg(e))
              } finally {
                setBusy(false)
              }
            }}
          >
            Confirmar importação
          </button>
        </div>
      )}
      {result && (
        <Alert kind="success">
          Importação concluída: {result.novos} novo(s), {result.atualizados} atualizado(s).{' '}
          <button className="link" onClick={onDone}>Ver estoque de chips</button>
        </Alert>
      )}
    </>
  )
}

function RejectedTable({ rows }: { rows: Summary['recusados'] }) {
  return (
    <table className="table">
      <thead><tr><th>Linha</th><th>ICCID</th><th>Motivo</th></tr></thead>
      <tbody>
        {rows.slice(0, 50).map((r) => (
          <tr key={r.line}><td>{r.line}</td><td className="mono">{r.iccid}</td><td>{r.reason}</td></tr>
        ))}
      </tbody>
    </table>
  )
}

interface TransferRow {
  id: number
  number: number
  kind: 'ENTREGA' | 'DEVOLUCAO'
  technician: string
  technician_whatsapp: string
  clerk: string
  city: string
  count: number
  created_at: string
}

function History() {
  const { cidade } = useSession()
  const [list, setList] = useState<TransferRow[] | null>(null)
  const [open, setOpen] = useState<Receipt | null>(null)
  const [error, setError] = useState('')
  useEffect(() => {
    api.get<TransferRow[]>('/estoque/chips/transferencias').then(setList).catch((e) => setError(errMsg(e)))
  }, [cidade])
  if (!list) return error ? <Alert>{error}</Alert> : <Loading />
  return (
    <>
      {list.length === 0 ? <Empty>Nenhuma entrega ou devolução ainda.</Empty> : (
        <div className="card flush">
          <table className="table clickable">
            <thead><tr><th>Nº</th><th>Operação</th><th>Técnico</th><th className="num">Chips</th><th>Por</th><th>Quando</th></tr></thead>
            <tbody>
              {list.map((t) => (
                <tr
                  key={t.id}
                  onClick={async () => {
                    const d = await api.get<{ iccids: string[] }>(`/estoque/chips/transferencias/${t.id}`)
                    setOpen({ kind: t.kind, technician: t.technician, whatsapp: t.technician_whatsapp, iccids: d.iccids, city: t.city, at: t.created_at })
                  }}
                >
                  <td>{t.number}</td>
                  <td>{t.kind === 'ENTREGA' ? <Badge kind="info">Entrega</Badge> : <Badge kind="ok">Devolução</Badge>}</td>
                  <td>{t.technician}</td>
                  <td className="num">{t.count}</td>
                  <td>{t.clerk}</td>
                  <td>{dateTime(t.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {open && <TransferReceipt r={open} onClose={() => setOpen(null)} />}
    </>
  )
}
