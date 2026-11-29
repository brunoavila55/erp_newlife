import { Link } from 'react-router-dom'
import { ChevronRight } from 'lucide-react'
import { Empty, PageHeader } from '../components/ui'
import { useSession } from '../session'
import { Icon } from './icons'

/** Cadastros e ajustes que mudam pouco. O menu lateral fica só com o uso diário. */
export default function Configuracoes() {
  const { ctx } = useSession()
  const groups = ctx?.configuracoes ?? []
  return (
    <>
      <PageHeader title="Configurações" subtitle="Cadastros e ajustes que se mexem pouco. O trabalho do dia a dia fica no menu lateral." />
      {groups.length === 0 && <Empty>Sua conta não tem configurações para ajustar. Se precisar mudar algo, fale com o administrador do setor.</Empty>}
      <div className="tw:flex tw:flex-col tw:gap-7">
        {groups.map((g) => (
          <section key={g.key} aria-labelledby={`cfg-${g.key}`}>
            <h3 id={`cfg-${g.key}`} className="tw:mt-0 tw:flex tw:items-center tw:gap-1.5">
              <Icon name={g.icone} size={14} className="tw:text-accent" /> {g.nome}
            </h3>
            <div className="tw:grid tw:grid-cols-[repeat(auto-fill,minmax(min(100%,270px),1fr))] tw:gap-2.5">
              {g.itens.map((it) => (
                <Link
                  key={it.rota}
                  to={it.rota}
                  className="tw:group tw:flex tw:items-start tw:gap-3 tw:rounded-card tw:border tw:border-line tw:bg-surface tw:p-3.5 tw:text-fg tw:shadow-card tw:transition tw:duration-150 tw:hover:-translate-y-px tw:hover:border-accent tw:hover:no-underline tw:hover:shadow-pop tw:focus-visible:border-accent"
                >
                  <span className="tw:flex tw:size-9 tw:shrink-0 tw:items-center tw:justify-center tw:rounded-[10px] tw:bg-info tw:text-accent">
                    <Icon name={it.icone} size={19} />
                  </span>
                  <span className="tw:flex tw:min-w-0 tw:flex-1 tw:flex-col tw:gap-0.5">
                    <span className="tw:font-semibold">{it.nome}</span>
                    {it.ajuda && <span className="tw:text-[12.5px] tw:leading-snug tw:text-fg-2">{it.ajuda}</span>}
                  </span>
                  <ChevronRight size={16} aria-hidden className="tw:mt-2.5 tw:shrink-0 tw:text-fg-2 tw:opacity-0 tw:transition tw:group-hover:translate-x-0.5 tw:group-hover:opacity-100" />
                </Link>
              ))}
            </div>
          </section>
        ))}
      </div>
    </>
  )
}
