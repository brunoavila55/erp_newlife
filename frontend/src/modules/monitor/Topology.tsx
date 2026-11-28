import { useEffect, useMemo, useRef, useState } from 'react'
import { Maximize2, Minus, Plus, Search } from 'lucide-react'
import { STATE, type MapData } from './shared'

interface Placed {
  id: number
  x: number
  y: number
  depth: number
  hasChildren: boolean
  hidden: number
}

const ROW = 34
const COL_GAP = 70
const CHAR = 7.2

/**
 * Layout hierárquico da esquerda para a direita: cada nível é uma coluna
 * com a largura do maior nome; folhas ganham linhas seguidas e o pai fica no
 * meio dos filhos. Ramos recolhidos escondem os descendentes.
 */
function layout(data: MapData, collapsed: Set<number>) {
  const byId = new Map(data.nodes.map((n) => [n.id, n]))
  const children = new Map<number, number[]>()
  const parent = new Map<number, number>()
  for (const l of data.links) {
    if (!l.hierarchy || !byId.has(l.source) || !byId.has(l.target)) continue
    parent.set(l.target, l.source)
    children.set(l.source, [...(children.get(l.source) ?? []), l.target])
  }
  for (const list of children.values()) list.sort((a, b) => byId.get(a)!.name.localeCompare(byId.get(b)!.name))
  const roots = data.nodes.filter((n) => !parent.has(n.id)).map((n) => n.id).sort((a, b) => byId.get(a)!.name.localeCompare(byId.get(b)!.name))
  const placed = new Map<number, Placed>()
  const colWidth: number[] = []
  let row = 0
  const count = (id: number): number => (children.get(id) ?? []).reduce((s, c) => s + 1 + count(c), 0)
  const visit = (id: number, depth: number): number => {
    const name = byId.get(id)!.name
    colWidth[depth] = Math.max(colWidth[depth] ?? 0, name.length * CHAR + 24)
    const kids = children.get(id) ?? []
    let y: number
    if (kids.length === 0 || collapsed.has(id)) {
      y = row++ * ROW
    } else {
      const ys = kids.map((k) => visit(k, depth + 1))
      y = (ys[0] + ys[ys.length - 1]) / 2
    }
    placed.set(id, { id, x: 0, y, depth, hasChildren: kids.length > 0, hidden: collapsed.has(id) ? count(id) : 0 })
    return y
  }
  for (const r of roots) {
    visit(r, 0)
    row += 0.5
  }
  const colX: number[] = []
  let acc = 0
  for (let i = 0; i < colWidth.length; i++) {
    colX[i] = acc
    acc += colWidth[i] + COL_GAP
  }
  for (const p of placed.values()) p.x = colX[p.depth]
  return { placed, parent, width: acc, height: row * ROW }
}

export default function Topology({ data, onSelect, compact }: { data: MapData; onSelect?: (id: number) => void; compact?: boolean }) {
  const [collapsed, setCollapsed] = useState<Set<number>>(new Set())
  const [selected, setSelected] = useState<number | null>(null)
  const [query, setQuery] = useState('')
  const { placed, parent, width, height } = useMemo(() => layout(data, collapsed), [data, collapsed])
  const box = useRef<HTMLDivElement>(null)
  const [view, setView] = useState({ x: -40, y: -20, k: 1 })
  const drag = useRef<{ x: number; y: number; vx: number; vy: number } | null>(null)

  const fit = () => {
    const el = box.current
    if (!el) return
    const k = Math.min(el.clientWidth / (width + 80), el.clientHeight / (height + 60), 1.4)
    setView({ x: -40, y: -30, k: Math.max(k, 0.2) })
  }
  useEffect(fit, [data.map.id]) // eslint-disable-line react-hooks/exhaustive-deps

  const path = useMemo(() => {
    const s = new Set<number>()
    for (let cur = selected; cur != null; cur = parent.get(cur) ?? null) s.add(cur)
    return s
  }, [selected, parent])

  const matches = useMemo(() => {
    const q = query.trim().toLowerCase()
    return q ? data.nodes.filter((n) => n.name.toLowerCase().includes(q) || n.target.includes(q)).map((n) => n.id) : []
  }, [query, data.nodes])

  const focus = (id: number) => {
    // Abre os ramos recolhidos acima do nó e centraliza.
    const open = new Set(collapsed)
    for (let cur = parent.get(id); cur != null; cur = parent.get(cur)) open.delete(cur)
    setCollapsed(open)
    setSelected(id)
    const p = placed.get(id)
    const el = box.current
    if (p && el) setView((v) => ({ ...v, x: p.x - el.clientWidth / 2 / v.k, y: p.y - el.clientHeight / 2 / v.k }))
  }

  const byId = new Map(data.nodes.map((n) => [n.id, n]))
  const curve = (a: Placed, b: Placed) => {
    const ax = a.x + 6
    const bx = b.x - 6
    const mx = (ax + bx) / 2
    return `M${ax},${a.y} C${mx},${a.y} ${mx},${b.y} ${bx},${b.y}`
  }
  const offline = data.nodes.filter((n) => n.state === 'offline').length

  return (
    <div className={'topology' + (compact ? ' compact' : '')}>
      {!compact && (
        <div className="topo-bar">
          <div className="search-input">
            <Search size={14} />
            <input placeholder="Buscar equipamento ou IP" value={query} onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && matches[0] && focus(matches[0])} />
          </div>
          {matches.length > 0 && <span className="small muted">{matches.length} encontrado(s) — Enter centraliza</span>}
          <span className="spacer" />
          <span className="small">{data.nodes.length} equipamentos{offline > 0 && <> · <strong className="danger-text">{offline} fora do ar</strong></>}</span>
          <button className="icon-btn" aria-label="Diminuir" onClick={() => setView((v) => ({ ...v, k: Math.max(0.2, v.k / 1.2) }))}><Minus size={16} /></button>
          <button className="icon-btn" aria-label="Aumentar" onClick={() => setView((v) => ({ ...v, k: Math.min(3, v.k * 1.2) }))}><Plus size={16} /></button>
          <button className="icon-btn" aria-label="Ajustar à tela" onClick={fit}><Maximize2 size={16} /></button>
        </div>
      )}
      <div
        ref={box}
        className="topo-canvas"
        onWheel={(e) => {
          const el = box.current!
          const r = el.getBoundingClientRect()
          const mx = e.clientX - r.left
          const my = e.clientY - r.top
          setView((v) => {
            const k = Math.min(3, Math.max(0.2, v.k * (e.deltaY < 0 ? 1.1 : 1 / 1.1)))
            return { k, x: v.x + mx / v.k - mx / k, y: v.y + my / v.k - my / k }
          })
        }}
        onPointerDown={(e) => {
          if ((e.target as Element).closest('.topo-node')) return
          drag.current = { x: e.clientX, y: e.clientY, vx: view.x, vy: view.y }
          ;(e.target as Element).setPointerCapture?.(e.pointerId)
        }}
        onPointerMove={(e) => {
          const d = drag.current
          if (d) setView((v) => ({ ...v, x: d.vx - (e.clientX - d.x) / v.k, y: d.vy - (e.clientY - d.y) / v.k }))
        }}
        onPointerUp={() => (drag.current = null)}
      >
        {data.nodes.length === 0 ? (
          <p className="muted center pad">Mapa vazio. Cadastre equipamentos em Configurações.</p>
        ) : (
          <svg width="100%" height="100%" role="img" aria-label={`Topologia ${data.map.name}`}>
            <g transform={`scale(${view.k}) translate(${-view.x},${-view.y})`}>
              {data.links.map((l) => {
                const a = placed.get(l.source)
                const b = placed.get(l.target)
                if (!a || !b) return null
                const down = byId.get(l.source)?.state === 'offline' || byId.get(l.target)?.state === 'offline'
                const onPath = path.has(l.source) && path.has(l.target) && l.hierarchy
                return (
                  <path key={l.id} d={l.hierarchy ? curve(a, b) : `M${a.x},${a.y} Q${(a.x + b.x) / 2},${Math.min(a.y, b.y) - 40} ${b.x},${b.y}`}
                    className={'topo-link' + (l.hierarchy ? '' : ' extra') + (down ? ' down' : '') + (onPath ? ' on-path' : '')} />
                )
              })}
              {[...placed.values()].map((p) => {
                const n = byId.get(p.id)!
                const s = STATE[n.state]
                const isMatch = matches.includes(p.id)
                return (
                  <g key={p.id} className={'topo-node' + (path.has(p.id) ? ' on-path' : '') + (isMatch ? ' match' : '')} transform={`translate(${p.x},${p.y})`}
                    onClick={() => { setSelected(p.id); onSelect?.(p.id) }}>
                    <title>{`${n.name} — ${n.target}\n${s.label}${n.latency_ms != null && n.state !== 'offline' ? ` · ${n.latency_ms} ms` : ''}`}</title>
                    {isMatch && <circle r={12} className="topo-halo" />}
                    <circle r={7} fill={s.color} stroke="#fff" strokeWidth={2} />
                    <text x={12} y={4} className="topo-label">{n.name}</text>
                    {p.hasChildren && (
                      <g className="topo-toggle" transform={`translate(-16,0)`} onClick={(e) => {
                        e.stopPropagation()
                        const c = new Set(collapsed)
                        if (c.has(p.id)) c.delete(p.id)
                        else c.add(p.id)
                        setCollapsed(c)
                      }}>
                        <circle r={6} />
                        <text y={3.5} textAnchor="middle">{collapsed.has(p.id) ? '+' : '−'}</text>
                      </g>
                    )}
                    {p.hidden > 0 && <text x={12 + n.name.length * CHAR + 6} y={4} className="topo-hidden">+{p.hidden}</text>}
                  </g>
                )
              })}
            </g>
          </svg>
        )}
      </div>
      {!compact && (
        <div className="legend">
          {(['online', 'offline', 'latencia', 'manutencao', 'pendente'] as const).map((k) => (
            <span key={k}><i style={{ background: STATE[k].color, borderRadius: '50%' }} /> {STATE[k].label}</span>
          ))}
          <span className="muted">Arraste para mover, role para aproximar. Linha tracejada: enlace adicional.</span>
        </div>
      )}
    </div>
  )
}
