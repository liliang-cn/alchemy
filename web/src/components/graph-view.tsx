import { forceCenter, forceCollide, forceLink, forceManyBody, forceSimulation, type SimulationLinkDatum, type SimulationNodeDatum } from "d3-force"
import { forwardRef, useEffect, useImperativeHandle, useMemo, useRef, useState } from "react"

import type { GraphHandle } from "@/components/graph-view-3d"
import type { Producer } from "@/lib/api"
import type { GEdge, GNode, Model } from "@/lib/graph"
import { cn } from "@/lib/utils"

export type Mark = "open" | "accepted" | "rejected" | "edited" | undefined

interface SimNode extends SimulationNodeDatum {
  id: string
  node: GNode
}
interface SimLink extends SimulationLinkDatum<SimNode> {
  edge: GEdge
}

export type Selection = { kind: "node" | "edge"; id: string } | null

const tone = (p?: Producer) =>
  p === "PRODUCER_LLM_EXTRACT" ? "var(--guess)" : p === "PRODUCER_HUMAN" ? "var(--human)" : p ? "var(--read)" : "var(--muted-foreground)"

export const GraphView = forwardRef<
  GraphHandle,
  {
    model: Model
    selection: Selection
    onSelect: (s: Selection) => void
    marks: Map<string, Mark>
    activeTypes?: Set<string>
    focusNeighbors?: boolean
  }
>(function GraphView({ model, selection, onSelect, marks, activeTypes, focusNeighbors }, ref) {
  const box = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState({ w: 800, h: 600 })
  const [, setTick] = useState(0)
  const [view, setView] = useState({ x: 0, y: 0, k: 1 })
  const drag = useRef<{ mode: "pan" | "node"; sx: number; sy: number; vx: number; vy: number; node?: SimNode } | null>(null)

  useEffect(() => {
    const el = box.current
    if (!el) return
    const ro = new ResizeObserver(([e]) => setSize({ w: e.contentRect.width, h: e.contentRect.height }))
    ro.observe(el)
    return () => ro.disconnect()
  }, [])

  const pos = useRef(new Map<string, { x: number; y: number }>())

  const sim = useMemo(() => {
    const nodes: SimNode[] = model.nodes.map((n) => ({ id: n.id, node: n, ...pos.current.get(n.id) }))
    const known = nodes.length > 0 && nodes.every((n) => pos.current.has(n.id))
    const byId = new Map(nodes.map((n) => [n.id, n]))
    const links: SimLink[] = model.edges
      .filter((e) => byId.has(e.from) && byId.has(e.to))
      .map((e) => ({ source: byId.get(e.from)!, target: byId.get(e.to)!, edge: e }))
    const s = forceSimulation(nodes)
      .force("link", forceLink(links).distance(160).strength(0.6))
      .force("charge", forceManyBody().strength(-700))
      .force("collide", forceCollide(42))
      .force("center", forceCenter(0, 0))
      .stop()
    if (!known) for (let i = 0; i < 300; i++) s.tick()
    for (const n of nodes) pos.current.set(n.id, { x: n.x ?? 0, y: n.y ?? 0 })
    return { s, nodes, links, known }
  }, [model])

  const neighborSet = useMemo(() => {
    if (!selection) return null
    const set = new Set<string>()
    if (selection.kind === "node") {
      set.add(selection.id)
      for (const e of model.edges) {
        if (e.from === selection.id) set.add(e.to)
        if (e.to === selection.id) set.add(e.from)
      }
    } else {
      const edge = model.edges.find((e) => e.id === selection.id)
      if (edge) {
        set.add(edge.from)
        set.add(edge.to)
      }
    }
    return set
  }, [model.edges, selection])

  const fitView = () => {
    if (!sim.nodes.length) return
    const xs = sim.nodes.map((n) => n.x ?? 0)
    const ys = sim.nodes.map((n) => n.y ?? 0)
    const [x0, x1, y0, y1] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)]
    const k = Math.min(1.4, (size.w - 160) / Math.max(1, x1 - x0), (size.h - 120) / Math.max(1, y1 - y0))
    setView({ k, x: size.w / 2 - ((x0 + x1) / 2) * k, y: size.h / 2 - ((y0 + y1) / 2) * k })
  }

  const focusNode = (id: string) => {
    const n = sim.nodes.find((x) => x.id === id)
    if (!n) return
    const k = Math.max(1.15, view.k)
    setView({ k, x: size.w / 2 - (n.x ?? 0) * k, y: size.h / 2 - (n.y ?? 0) * k })
  }

  useImperativeHandle(ref, () => ({
    fit: fitView,
    zoomIn: () =>
      setView((v) => {
        const k = Math.min(4, v.k * 1.25)
        return { k, x: size.w / 2 - ((size.w / 2 - v.x) / v.k) * k, y: size.h / 2 - ((size.h / 2 - v.y) / v.k) * k }
      }),
    zoomOut: () =>
      setView((v) => {
        const k = Math.max(0.2, v.k * 0.8)
        return { k, x: size.w / 2 - ((size.w / 2 - v.x) / v.k) * k, y: size.h / 2 - ((size.h / 2 - v.y) / v.k) * k }
      }),
    focusNode,
  }))

  useEffect(() => {
    sim.s.on("tick", () => {
      for (const n of sim.nodes) pos.current.set(n.id, { x: n.x ?? 0, y: n.y ?? 0 })
      setTick((t) => t + 1)
    })
    return () => {
      sim.s.stop()
      sim.s.on("tick", null)
    }
  }, [sim])

  useEffect(() => {
    if (!sim.nodes.length || sim.known) return
    fitView()
  }, [sim, size.w, size.h])

  const toWorld = (cx: number, cy: number) => {
    const r = box.current!.getBoundingClientRect()
    return { x: (cx - r.left - view.x) / view.k, y: (cy - r.top - view.y) / view.k }
  }

  const onWheel = (e: React.WheelEvent) => {
    const r = box.current!.getBoundingClientRect()
    const px = e.clientX - r.left
    const py = e.clientY - r.top
    const k = Math.min(4, Math.max(0.2, view.k * Math.exp(-e.deltaY * 0.0015)))
    setView({ k, x: px - ((px - view.x) / view.k) * k, y: py - ((py - view.y) / view.k) * k })
  }

  const onPointerMove = (e: React.PointerEvent) => {
    const d = drag.current
    if (!d) return
    if (d.mode === "pan") {
      setView((v) => ({ ...v, x: d.vx + e.clientX - d.sx, y: d.vy + e.clientY - d.sy }))
    } else if (d.node) {
      const w = toWorld(e.clientX, e.clientY)
      d.node.fx = w.x
      d.node.fy = w.y
      sim.s.alpha(0.3).restart()
    }
  }

  const endDrag = () => {
    const d = drag.current
    if (d?.node) {
      d.node.fx = null
      d.node.fy = null
      sim.s.alphaTarget(0)
    }
    drag.current = null
  }

  const selected = (kind: "node" | "edge", id: string) => selection?.kind === kind && selection.id === id
  const typeFilterOn = !!activeTypes && activeTypes.size > 0
  const nodeDimmed = (n: GNode) =>
    marks.get(n.id) === "rejected" ||
    (typeFilterOn && !activeTypes.has(n.type || "untyped")) ||
    (!!focusNeighbors && !!neighborSet && !neighborSet.has(n.id))

  return (
    <div
      ref={box}
      className="absolute inset-0 cursor-grab touch-none overflow-hidden bg-[radial-gradient(var(--border)_1px,transparent_1px)] [background-size:20px_20px] active:cursor-grabbing"
      onWheel={onWheel}
      onPointerDown={(e) => {
        drag.current = { mode: "pan", sx: e.clientX, sy: e.clientY, vx: view.x, vy: view.y }
        ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
      }}
      onPointerMove={onPointerMove}
      onPointerUp={(e) => {
        const d = drag.current
        const still = d && Math.abs(e.clientX - d.sx) + Math.abs(e.clientY - d.sy) < 4
        if (still) onSelect(d.node ? { kind: "node", id: d.node.id } : null)
        endDrag()
      }}
    >
      <svg width={size.w} height={size.h} className="absolute inset-0 block select-none">
        <defs>
          {["edge", "sel"].map((m) => (
            <marker key={m} id={`arrow-${m}`} viewBox="0 0 10 10" refX="10" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
              <path d="M0,0 L10,5 L0,10 z" fill={m === "sel" ? "var(--primary)" : "var(--edge)"} />
            </marker>
          ))}
        </defs>
        <g transform={`translate(${view.x},${view.y}) scale(${view.k})`}>
          {sim.links.map((l) => {
            const a = l.source as SimNode
            const b = l.target as SimNode
            const dx = (b.x ?? 0) - (a.x ?? 0)
            const dy = (b.y ?? 0) - (a.y ?? 0)
            const len = Math.hypot(dx, dy) || 1
            const r = 20
            const x1 = (a.x ?? 0) + (dx / len) * r
            const y1 = (a.y ?? 0) + (dy / len) * r
            const x2 = (b.x ?? 0) - (dx / len) * (r + 3)
            const y2 = (b.y ?? 0) - (dy / len) * (r + 3)
            const sel = selected("edge", l.edge.id)
            const mark = marks.get(l.edge.id)
            const dimmed =
              mark === "rejected" ||
              (focusNeighbors && neighborSet && !(neighborSet.has(l.edge.from) && neighborSet.has(l.edge.to))) ||
              (typeFilterOn && (!activeTypes.has(a.node.type || "untyped") || !activeTypes.has(b.node.type || "untyped")))
            return (
              <g
                key={l.edge.id}
                className="cursor-pointer"
                opacity={dimmed ? 0.18 : 1}
                onPointerDown={(e) => e.stopPropagation()}
                onClick={() => onSelect({ kind: "edge", id: l.edge.id })}
              >
                <line x1={x1} y1={y1} x2={x2} y2={y2} stroke="transparent" strokeWidth={14} />
                <line
                  x1={x1}
                  y1={y1}
                  x2={x2}
                  y2={y2}
                  stroke={sel ? "var(--primary)" : l.edge.producer === "PRODUCER_LLM_EXTRACT" ? "var(--guess)" : "var(--edge)"}
                  strokeWidth={sel ? 2.5 : 1.5}
                  strokeDasharray={l.edge.producer === "PRODUCER_LLM_EXTRACT" ? "5 4" : undefined}
                  markerEnd={`url(#arrow-${sel ? "sel" : "edge"})`}
                />
                <text
                  x={(x1 + x2) / 2}
                  y={(y1 + y2) / 2 - 5}
                  textAnchor="middle"
                  className={cn("fill-muted-foreground text-[10px] font-medium tracking-wide", sel && "fill-primary")}
                  style={{ paintOrder: "stroke", stroke: "var(--background)", strokeWidth: 3 }}
                >
                  {l.edge.type}
                  {mark === "open" ? " •" : ""}
                </text>
              </g>
            )
          })}
          {sim.nodes.map((n) => {
            const sel = selected("node", n.id)
            const mark = marks.get(n.id)
            const c = tone(n.node.producer)
            const dimmed = nodeDimmed(n.node)
            return (
              <g
                key={n.id}
                transform={`translate(${n.x ?? 0},${n.y ?? 0})`}
                className="cursor-pointer"
                opacity={dimmed ? 0.2 : 1}
                onPointerDown={(e) => {
                  e.stopPropagation()
                  drag.current = { mode: "node", sx: e.clientX, sy: e.clientY, vx: 0, vy: 0, node: n }
                  box.current?.setPointerCapture(e.pointerId)
                }}
              >
                {sel && <circle r={27} fill="none" stroke="var(--primary)" strokeWidth={2} opacity={0.5} />}
                <circle
                  r={20}
                  fill="var(--card)"
                  stroke={c}
                  strokeWidth={mark === "open" ? 3 : 2}
                  strokeDasharray={n.node.producer === "PRODUCER_LLM_EXTRACT" ? "4 3" : undefined}
                />
                <circle r={7} fill={c} opacity={mark === "accepted" || mark === "edited" ? 1 : 0.85} />
                {mark === "open" && <circle cx={15} cy={-15} r={5} fill="var(--guess)" stroke="var(--card)" strokeWidth={2} />}
                {(mark === "accepted" || mark === "edited") && <circle cx={15} cy={-15} r={5} fill="var(--human)" stroke="var(--card)" strokeWidth={2} />}
                <text
                  y={34}
                  textAnchor="middle"
                  className={cn("fill-foreground text-[12px] font-medium", sel && "font-semibold")}
                  style={{ paintOrder: "stroke", stroke: "var(--background)", strokeWidth: 4 }}
                >
                  {n.node.name}
                </text>
                {n.node.type && (
                  <text y={47} textAnchor="middle" className="fill-muted-foreground text-[10px]" style={{ paintOrder: "stroke", stroke: "var(--background)", strokeWidth: 3 }}>
                    {n.node.type}
                  </text>
                )}
              </g>
            )
          })}
        </g>
      </svg>
    </div>
  )
})
