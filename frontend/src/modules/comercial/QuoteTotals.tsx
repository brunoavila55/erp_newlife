import { brl, dateBR, pct } from '../../format'
import type { Calc } from '../../types'

/** Resumo de valores do orçamento (usado no editor e na visualização). */
export default function QuoteTotals({ calc, compact }: { calc: Calc; compact?: boolean }) {
  return (
    <div className="totals">
      {!compact && (
        <table className="items">
          <tbody>
            {calc.items.length === 0 && (
              <tr><td className="muted">Nenhum item escolhido.</td></tr>
            )}
            {calc.items.map((it, i) => (
              <tr key={i}>
                <td>
                  <div>{it.name}{it.qty > 1 && <span className="muted"> × {it.qty}</span>}</div>
                  {it.detail && <div className="muted small">{it.detail}</div>}
                </td>
                <td className="num">
                  {brl(it.monthly)}
                  {it.once > 0 && <div className="muted small">+ {brl(it.once)} único</div>}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <dl className="sum">
        <dt>Subtotal mensal</dt><dd>{brl(calc.subtotal_monthly)}</dd>
        {calc.discount_cents > 0 && (
          <><dt>Desconto ({pct(calc.discount_bp)})</dt><dd className="neg">− {brl(calc.discount_cents)}</dd></>
        )}
        {calc.charges.map((c, i) => (
          <span className="contents" key={i}>
            <dt>{c.name}{c.kind === 'percent' ? ` (${pct(c.value)})` : ''}{c.base === 'once' ? ' · único' : ''}</dt>
            <dd>{brl(c.amount)}</dd>
          </span>
        ))}
      </dl>
      <div className="total-main">
        <span>Mensalidade</span>
        <strong>{brl(calc.total_monthly)}</strong>
      </div>
      {calc.total_once > 0 && (
        <div className="total-line"><span>Valores únicos</span><strong>{brl(calc.total_once)}</strong></div>
      )}
      <div className="invoice">
        <div className="total-line">
          <span>1ª fatura</span>
          <strong>{brl(calc.first_invoice)}</strong>
        </div>
        {calc.prorata ? (
          <p className="muted small">
            Vence em {dateBR(calc.prorata.first_due_date)}: pró-rata de {calc.prorata.days} dia(s) ({brl(calc.prorata.amount)})
            {calc.total_once > 0 && <> + valores únicos</>}.
          </p>
        ) : (
          <p className="muted small">Mensalidade + valores únicos. Informe ativação e vencimento para calcular o pró-rata.</p>
        )}
      </div>
      {calc.fidelity && (
        <p className="fidelity small">
          Fidelidade de {calc.fidelity.months} meses
          {calc.fidelity.penalty_cents ? ` · multa até ${brl(calc.fidelity.penalty_cents)}` : ''}
          {calc.fidelity.notes ? ` · ${calc.fidelity.notes}` : ''}
        </p>
      )}
    </div>
  )
}
