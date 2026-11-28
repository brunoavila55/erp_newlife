import type { CustomerField } from '../../types'

const digits = (v: string) => v.replace(/\D/g, '')

function mask(type: string, raw: string): string {
  const d = digits(raw)
  switch (type) {
    case 'cpf':
      return d.slice(0, 11).replace(/(\d{3})(\d)/, '$1.$2').replace(/(\d{3})(\d)/, '$1.$2').replace(/(\d{3})(\d{1,2})$/, '$1-$2')
    case 'cnpj':
      return d.slice(0, 14).replace(/^(\d{2})(\d)/, '$1.$2').replace(/^(\d{2})\.(\d{3})(\d)/, '$1.$2.$3').replace(/\.(\d{3})(\d)/, '.$1/$2').replace(/(\d{4})(\d)/, '$1-$2')
    case 'cep':
      return d.slice(0, 8).replace(/(\d{5})(\d)/, '$1-$2')
    case 'phone': {
      const p = d.slice(0, 11)
      if (p.length <= 2) return p
      if (p.length <= 6) return `(${p.slice(0, 2)}) ${p.slice(2)}`
      if (p.length <= 10) return `(${p.slice(0, 2)}) ${p.slice(2, 6)}-${p.slice(6)}`
      return `(${p.slice(0, 2)}) ${p.slice(2, 7)}-${p.slice(7)}`
    }
  }
  return raw
}

export default function CustomerInput({ field, value, onChange }: { field: CustomerField; value: string; onChange: (v: string) => void }) {
  const t = field.field_type
  if (t === 'textarea') return <textarea rows={2} value={value} onChange={(e) => onChange(e.target.value)} />
  if (t === 'select')
    return (
      <select value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Selecione…</option>
        {field.options.map((o) => <option key={o}>{o}</option>)}
      </select>
    )
  const htmlType = t === 'email' ? 'email' : t === 'date' ? 'date' : 'text'
  const inputMode = ['cpf', 'cnpj', 'cep', 'phone', 'number'].includes(t) ? 'numeric' : undefined
  return (
    <input
      type={htmlType}
      inputMode={inputMode}
      value={value}
      onChange={(e) => onChange(['cpf', 'cnpj', 'cep', 'phone'].includes(t) ? mask(t, e.target.value) : e.target.value)}
    />
  )
}
