import { useEffect, useState } from 'react'
import { api, errMsg } from '../../api'
import { useComercial } from './context'
import { Alert, Field, Loading, PageHeader, Toggle } from '../../components/ui'
import type { City, Settings } from '../../types'

export default function SettingsPage() {
  const { refreshSettings } = useComercial()
  const [s, setS] = useState<Settings | null>(null)
  const [dueText, setDueText] = useState('')
  const [msg, setMsg] = useState<{ kind: 'error' | 'success'; text: string } | null>(null)

  const [cities, setCities] = useState<City[]>([])

  useEffect(() => {
    api.get<Settings>('/comercial/settings').then((v) => {
      setS({ ...v, company_addresses: v.company_addresses ?? {} })
      setDueText(v.due_days.join(', '))
    })
    api.get<City[]>('/cidades').then(setCities).catch(() => setCities([]))
  }, [])

  if (!s) return <Loading />
  const set = <K extends keyof Settings>(k: K, v: Settings[K]) => setS({ ...s, [k]: v })

  return (
    <>
      <PageHeader title="Configurações" />
      {msg && <Alert kind={msg.kind}>{msg.text}</Alert>}
      <form
        onSubmit={async (e) => {
          e.preventDefault()
          const due_days = dueText.split(/[,\s;]+/).filter(Boolean).map(Number)
          try {
            const saved = await api.put<Settings>('/comercial/settings', { ...s, due_days })
            setS(saved)
            setDueText(saved.due_days.join(', '))
            await refreshSettings()
            setMsg({ kind: 'success', text: 'Configurações salvas.' })
          } catch (err) {
            setMsg({ kind: 'error', text: errMsg(err) })
          }
        }}
      >
        <section className="card">
          <h2>Empresa (cabeçalho da proposta)</h2>
          <div className="form-grid">
            <Field label="Nome"><input value={s.company_name} onChange={(e) => set('company_name', e.target.value)} /></Field>
            <Field label="CNPJ"><input value={s.company_doc} onChange={(e) => set('company_doc', e.target.value)} /></Field>
            <Field label="Telefone"><input value={s.company_phone} onChange={(e) => set('company_phone', e.target.value)} /></Field>
            <Field label="E-mail"><input value={s.company_email} onChange={(e) => set('company_email', e.target.value)} /></Field>
          </div>
          <h3>Endereço por cidade</h3>
          <p className="muted small">
            A proposta usa o endereço da cidade em que o orçamento foi criado. Cidade sem endereço próprio usa o endereço padrão.
          </p>
          <div className="form-grid">
            {cities.filter((c) => c.active).map((c) => (
              <Field key={c.id} label={c.name}>
                <input
                  value={s.company_addresses[c.id] ?? ''}
                  placeholder={s.company_address || 'Rua, número, bairro'}
                  onChange={(e) => set('company_addresses', { ...s.company_addresses, [c.id]: e.target.value })}
                />
              </Field>
            ))}
            <div className="span-2">
              <Field label="Endereço padrão" hint="Para cidades sem endereço próprio e orçamentos sem cidade">
                <input value={s.company_address} onChange={(e) => set('company_address', e.target.value)} />
              </Field>
            </div>
          </div>
        </section>
        <section className="card">
          <h2>Orçamentos</h2>
          <div className="form-grid">
            <Field label="Validade da proposta (dias)"><input type="number" min={1} value={s.quote_validity_days} onChange={(e) => set('quote_validity_days', Number(e.target.value))} /></Field>
            <Field label="Reserva de linha (dias)" hint="Depois disso a linha volta para o estoque se o orçamento não for aprovado">
              <input type="number" min={1} value={s.line_reservation_days} onChange={(e) => set('line_reservation_days', Number(e.target.value))} />
            </Field>
            <Field label="Dias de vencimento permitidos" hint="Separados por vírgula (1 a 28). Vazio = qualquer dia.">
              <input value={dueText} onChange={(e) => setDueText(e.target.value)} />
            </Field>
            <Toggle checked={s.prorata_enabled} onChange={(v) => set('prorata_enabled', v)} label="Calcular pró-rata na 1ª fatura" />
          </div>
        </section>
        <section className="card">
          <h2>Proposta em PDF</h2>
          <Toggle checked={s.pdf_enabled} onChange={(v) => set('pdf_enabled', v)} label="Permitir gerar PDF da proposta" />
          <Field label="Rodapé do PDF"><input value={s.pdf_footer} onChange={(e) => set('pdf_footer', e.target.value)} /></Field>
        </section>
        <button className="btn btn-primary">Salvar configurações</button>
      </form>
    </>
  )
}
