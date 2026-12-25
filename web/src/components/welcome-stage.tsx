import { ArrowRight, CheckCircle2, Database, FileSpreadsheet, FileText, GitFork, Loader2, Plus, ShieldCheck, Sparkles } from "lucide-react"
import { useEffect, useState } from "react"

import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"

interface StageDef {
  step: string
  title: string
  tag: string
  hint: string
}

const STAGES: StageDef[] = [
  { step: "01", title: "Upload", tag: "SQL · DOCX · PDF · PPTX · XLSX · IMG", hint: "Drop files or paste text" },
  { step: "02", title: "Extract", tag: "Ontology + JSON Schema", hint: "Deterministic + LLM pass" },
  { step: "03", title: "Review", tag: "Conflicts · Provenance", hint: "Accept, reject, or edit" },
  { step: "04", title: "Explore", tag: "3D LiveView · 6 Stores · MCP", hint: "Inspect & export graph" },
]

const SOURCES = [
  { id: "sql", name: "shop.sql", badge: "DDL", y: 66, tone: "read" as const },
  { id: "docx", name: "spec.docx", badge: "DOCX", y: 132, tone: "guess" as const },
  { id: "md", name: "team.md", badge: "MD", y: 198, tone: "guess" as const },
  { id: "xlsx", name: "infra.xlsx", badge: "XLSX", y: 264, tone: "read" as const },
]

const GRAPH_NODES = [
  { id: "alice", label: "Alice", type: "Person", x: 598, y: 88, tone: "guess" as const },
  { id: "ravel", label: "Ravel", type: "Service", x: 706, y: 158, tone: "read" as const },
  { id: "northstar", label: "Northstar", type: "Org", x: 586, y: 218, tone: "human" as const },
  { id: "pg", label: "Postgres", type: "DB", x: 742, y: 254, tone: "read" as const },
  { id: "eu", label: "k3s-eu", type: "Cluster", x: 728, y: 74, tone: "read" as const },
]

const GRAPH_EDGES = [
  { from: 0, to: 1, label: "LEADS", dashed: true },
  { from: 0, to: 2, label: "WORKS_AT", dashed: true },
  { from: 1, to: 3, label: "STORES_IN", dashed: false },
  { from: 1, to: 4, label: "RUNS_ON", dashed: false },
]

const SINKS = ["CortexDB", "Neo4j", "pgvector", "Qdrant", "Dgraph", "RDF", "MCP"]

const TONE_COLOR = {
  read: "var(--read)",
  guess: "var(--guess)",
  human: "var(--human)",
} as const

export function WelcomeStage({
  onNewJob,
  onRunDemo,
  demoBusy,
}: {
  onNewJob: () => void
  onRunDemo: () => void
  demoBusy: boolean
}) {
  const [stage, setStage] = useState(0)
  const [paused, setPaused] = useState(false)

  useEffect(() => {
    if (paused) return
    const t = window.setInterval(() => {
      setStage((s) => (s + 1) % STAGES.length)
    }, 3200)
    return () => window.clearInterval(t)
  }, [paused])

  return (
    <div
      className="relative flex min-h-full flex-col items-center justify-center overflow-hidden px-6 py-8"
      style={{
        backgroundImage: "radial-gradient(color-mix(in oklab, var(--border) 75%, transparent) 1px, transparent 1px)",
        backgroundSize: "22px 22px",
      }}
    >
      {/* Subtle daylight ambient glow */}
      <div
        className="pointer-events-none absolute top-1/2 left-1/2 h-[460px] w-[760px] -translate-x-1/2 -translate-y-1/2 rounded-full opacity-35 blur-3xl"
        style={{
          background:
            "radial-gradient(circle at 30% 45%, color-mix(in oklab, var(--read) 16%, transparent), transparent 55%), radial-gradient(circle at 72% 55%, color-mix(in oklab, var(--human) 14%, transparent), transparent 52%)",
        }}
      />

      <div className="relative z-10 flex w-full max-w-4xl flex-col gap-6">
        {/* Top bar: Brand + Actions */}
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-3">
            <h1 className="text-2xl font-semibold tracking-tight text-foreground">Files to verified knowledge graph</h1>
          </div>
          <div className="flex items-center gap-2">
            <Button onClick={onNewJob} className="h-9 gap-1.5 px-4 text-xs font-medium">
              <Plus className="size-3.5" />
              New job
            </Button>
            <Button variant="outline" onClick={onRunDemo} disabled={demoBusy} className="h-9 gap-1.5 bg-card px-4 text-xs font-medium">
              {demoBusy ? <Loader2 className="size-3.5 animate-spin" /> : <Sparkles className="size-3.5 text-[var(--read)]" />}
              Try 3D demo
            </Button>
          </div>
        </div>

        {/* Interactive Animated Pipeline Canvas */}
        <div
          className="relative overflow-hidden rounded-xl border bg-card/95 shadow-xs backdrop-blur"
          onMouseEnter={() => setPaused(true)}
          onMouseLeave={() => setPaused(false)}
        >
          <div className="flex items-center justify-between border-b bg-muted/30 px-4 py-2">
            <div className="flex items-center gap-2 text-xs font-medium">
              <span className="inline-flex size-2 rounded-full bg-emerald-500" />
              <span className="font-mono text-muted-foreground">STEP {STAGES[stage].step}</span>
              <ArrowRight className="size-3 text-muted-foreground" />
              <span className="font-semibold text-foreground">{STAGES[stage].title}</span>
            </div>
            <span className="font-mono text-[11px] text-muted-foreground">{STAGES[stage].tag}</span>
          </div>

          <div className="relative px-3 py-4">
            <svg viewBox="0 0 840 330" className="h-auto w-full select-none" role="img" aria-label="Alchemy pipeline animation">
              <defs>
                <marker id="w-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                  <path d="M0,1 L9,5 L0,9 z" fill="var(--edge)" />
                </marker>
                <marker id="w-arrow-active" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
                  <path d="M0,1 L9,5 L0,9 z" fill="var(--read)" />
                </marker>
                <filter id="w-glow" x="-40%" y="-40%" width="180%" height="180%">
                  <feGaussianBlur stdDeviation="2.5" result="blur" />
                  <feMerge>
                    <feMergeNode in="blur" />
                    <feMergeNode in="SourceGraphic" />
                  </feMerge>
                </filter>
              </defs>

              {/* Flow paths: Sources -> Core */}
              {SOURCES.map((src, i) => {
                const pathId = `in-path-${src.id}`
                const d = `M 190 ${src.y} C 265 ${src.y}, 280 165, 344 165`
                const active = stage === 0 || stage === 1
                const color = TONE_COLOR[src.tone]
                return (
                  <g key={src.id}>
                    <path
                      id={pathId}
                      d={d}
                      fill="none"
                      stroke={active ? color : "var(--border)"}
                      strokeWidth={active ? 1.8 : 1.2}
                      strokeOpacity={active ? 0.65 : 0.9}
                      strokeDasharray={src.tone === "guess" ? "4 4" : undefined}
                      className={active ? "alchemy-dash" : undefined}
                    />
                    <circle r={active ? 3.5 : 2.2} fill={color} filter="url(#w-glow)" opacity={active ? 0.95 : 0.35}>
                      <animateMotion dur={`${2.0 + i * 0.25}s`} repeatCount="indefinite" begin={`${i * 0.35}s`}>
                        <mpath href={`#${pathId}`} />
                      </animateMotion>
                    </circle>
                  </g>
                )
              })}

              {/* Flow paths: Core -> Graph nodes */}
              {GRAPH_NODES.slice(0, 3).map((n, i) => {
                const pathId = `out-path-${n.id}`
                const d = `M 466 165 C 516 165, 526 ${n.y}, ${n.x - 24} ${n.y}`
                const active = stage >= 1
                const color = TONE_COLOR[n.tone]
                return (
                  <g key={n.id}>
                    <path
                      id={pathId}
                      d={d}
                      fill="none"
                      stroke={active ? color : "var(--border)"}
                      strokeWidth={active ? 1.8 : 1.2}
                      strokeOpacity={active ? 0.55 : 0.8}
                      strokeDasharray="4 4"
                      className={active ? "alchemy-dash" : undefined}
                    />
                    {active && (
                      <circle r={3.2} fill={color} filter="url(#w-glow)">
                        <animateMotion dur={`${2.1 + i * 0.3}s`} repeatCount="indefinite" begin={`${i * 0.4}s`}>
                          <mpath href={`#${pathId}`} />
                        </animateMotion>
                      </circle>
                    )}
                  </g>
                )
              })}

              {/* Left column: Source cards */}
              {SOURCES.map((src, i) => {
                const active = stage === 0
                const color = TONE_COLOR[src.tone]
                return (
                  <g key={src.id} transform={`translate(34, ${src.y - 21})`} className={active ? "alchemy-float" : undefined} style={{ animationDelay: `${i * 0.2}s` }}>
                    <rect
                      width="156"
                      height="42"
                      rx="9"
                      fill="var(--card)"
                      stroke={active ? color : "var(--border)"}
                      strokeWidth={active ? 1.6 : 1}
                    />
                    <circle cx="18" cy="21" r="4.5" fill={color} />
                    <text x="31" y="25" className="fill-foreground font-mono text-[12px] font-medium">
                      {src.name}
                    </text>
                    <rect x="114" y="11" width="32" height="20" rx="5" fill="var(--secondary)" />
                    <text x="130" y="24.5" textAnchor="middle" className="fill-muted-foreground font-mono text-[9.5px] font-semibold">
                      {src.badge}
                    </text>
                  </g>
                )
              })}

              {/* Center: Alchemy Core Engine */}
              <g transform="translate(405, 165)">
                {/* Expanding pulse ring */}
                <circle
                  r="58"
                  fill="none"
                  stroke={stage === 1 ? "var(--guess)" : stage === 2 ? "var(--human)" : "var(--read)"}
                  strokeWidth="1.5"
                  className="alchemy-pulse-ring"
                />
                {/* Outer orbit (deterministic read) */}
                <g className="alchemy-orbit">
                  <circle r="60" fill="none" stroke="var(--read)" strokeOpacity="0.35" strokeWidth="1.5" strokeDasharray="34 14 8 14" />
                  <circle cx="60" cy="0" r="4" fill="var(--read)" />
                </g>
                {/* Inner orbit (LLM extract) */}
                <g className="alchemy-orbit-rev">
                  <circle r="46" fill="none" stroke="var(--guess)" strokeOpacity="0.65" strokeWidth="1.6" strokeDasharray="6 6" />
                  <circle cx="-46" cy="0" r="3.5" fill="var(--guess)" />
                </g>
                {/* Core disc */}
                <circle r="35" fill="var(--card)" stroke="var(--foreground)" strokeOpacity="0.16" strokeWidth="1.5" />
                <circle cx="-7" cy="0" r="6.5" fill="var(--read)" />
                <circle cx="8" cy="0" r="5.5" fill="none" stroke="var(--guess)" strokeWidth="2.2" strokeDasharray="3 2.2" />

                {/* Floating engine badge */}
                <g transform="translate(-54, 72)">
                  <rect width="108" height="22" rx="11" fill="var(--card)" stroke="var(--border)" />
                  <text x="54" y="14.5" textAnchor="middle" className="fill-foreground font-mono text-[10px] font-semibold">
                    {stage === 0 ? "READ & CHUNK" : stage === 1 ? "EXTRACT + CHECK" : stage === 2 ? "REVIEW GATE" : "VERIFIED GRAPH"}
                  </text>
                </g>
              </g>

              {/* Right: Live Knowledge Graph */}
              <g>
                {GRAPH_EDGES.map((e, i) => {
                  const a = GRAPH_NODES[e.from]
                  const b = GRAPH_NODES[e.to]
                  const dx = b.x - a.x
                  const dy = b.y - a.y
                  const len = Math.hypot(dx, dy) || 1
                  const x1 = a.x + (dx / len) * 22
                  const y1 = a.y + (dy / len) * 22
                  const x2 = b.x - (dx / len) * 25
                  const y2 = b.y - (dy / len) * 25
                  const lit = stage >= 2
                  return (
                    <g key={i} opacity={stage === 0 ? 0.35 : 1} className="transition-opacity duration-500">
                      <line
                        x1={x1}
                        y1={y1}
                        x2={x2}
                        y2={y2}
                        stroke={lit ? "var(--read)" : "var(--edge)"}
                        strokeWidth={lit ? 1.8 : 1.3}
                        strokeDasharray={e.dashed ? "4 3" : undefined}
                        markerEnd={lit ? "url(#w-arrow-active)" : "url(#w-arrow)"}
                      />
                      <text
                        x={(x1 + x2) / 2}
                        y={(y1 + y2) / 2 - 5}
                        textAnchor="middle"
                        className="fill-muted-foreground font-mono text-[8.5px] font-medium"
                        style={{ paintOrder: "stroke", stroke: "var(--card)", strokeWidth: 3 }}
                      >
                        {e.label}
                      </text>
                    </g>
                  )
                })}

                {GRAPH_NODES.map((n, i) => {
                  const color = TONE_COLOR[n.tone]
                  const highlighted = stage >= 2 || (stage === 1 && i < 3)
                  return (
                    <g key={n.id} transform={`translate(${n.x}, ${n.y})`} opacity={stage === 0 ? 0.45 : 1} className="transition-opacity duration-500">
                      {highlighted && <circle r="24" fill="none" stroke={color} strokeOpacity="0.22" strokeWidth="4" />}
                      <circle
                        r="18"
                        fill="var(--card)"
                        stroke={color}
                        strokeWidth="2"
                        strokeDasharray={n.tone === "guess" ? "4 3" : undefined}
                      />
                      <circle r="6" fill={color} />
                      {stage >= 2 && (
                        <circle cx="13" cy="-13" r="4.5" fill="var(--human)" stroke="var(--card)" strokeWidth="1.8" />
                      )}
                      <text
                        y="31"
                        textAnchor="middle"
                        className="fill-foreground text-[11px] font-semibold"
                        style={{ paintOrder: "stroke", stroke: "var(--card)", strokeWidth: 3 }}
                      >
                        {n.label}
                      </text>
                      <text y="42" textAnchor="middle" className="fill-muted-foreground font-mono text-[9px]">
                        {n.type}
                      </text>
                    </g>
                  )
                })}

                {/* Provenance callout pill during Stage 2/3 */}
                <g
                  transform="translate(546, 14)"
                  opacity={stage >= 2 ? 1 : 0}
                  className="transition-opacity duration-500"
                >
                  <rect width="234" height="28" rx="14" fill="var(--card)" stroke="var(--human)" strokeWidth="1.2" />
                  <circle cx="16" cy="14" r="4" fill="var(--human)" />
                  <text x="27" y="17.5" className="fill-foreground font-mono text-[10px] font-medium">
                    spec.docx #2 · 0.96 · reviewed ✓
                  </text>
                </g>
              </g>
            </svg>
          </div>

          {/* Bottom sink strip */}
          <div className="flex flex-wrap items-center justify-between gap-2 border-t bg-muted/25 px-4 py-2.5">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="mr-1 font-mono text-[10px] font-semibold tracking-wider text-muted-foreground uppercase">Output</span>
              {SINKS.map((s, idx) => (
                <span
                  key={s}
                  className={cn(
                    "rounded-md border px-2 py-0.5 font-mono text-[11px] transition-colors duration-300",
                    stage === 3
                      ? "border-[var(--read)]/40 bg-[var(--read)]/8 font-medium text-foreground"
                      : "border-border bg-card text-muted-foreground",
                  )}
                  style={{ transitionDelay: `${idx * 40}ms` }}
                >
                  {s}
                </span>
              ))}
            </div>
            <div className="flex items-center gap-3 text-[11px] text-muted-foreground">
              <span className="inline-flex items-center gap-1">
                <span className="size-2 rounded-full bg-[var(--read)]" />
                read
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="size-2 rounded-full bg-[var(--guess)]" />
                inferred
              </span>
              <span className="inline-flex items-center gap-1">
                <span className="size-2 rounded-full bg-[var(--human)]" />
                stated
              </span>
            </div>
          </div>
        </div>

        {/* Interactive 4-step rail */}
        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
          {STAGES.map((st, idx) => {
            const active = stage === idx
            const Icon = idx === 0 ? FileText : idx === 1 ? ShieldCheck : idx === 2 ? CheckCircle2 : GitFork
            return (
              <button
                key={st.step}
                type="button"
                onClick={() => {
                  setStage(idx)
                  setPaused(true)
                }}
                className={cn(
                  "flex flex-col items-start gap-1.5 rounded-lg border p-3 text-left transition-all",
                  active
                    ? "border-foreground bg-card shadow-2xs ring-1 ring-foreground"
                    : "border-border bg-card/70 hover:border-foreground/30 hover:bg-card",
                )}
              >
                <div className="flex w-full items-center justify-between">
                  <span className="font-mono text-[11px] font-semibold text-muted-foreground">{st.step}</span>
                  <Icon className={cn("size-3.5", active ? "text-[var(--read)]" : "text-muted-foreground")} />
                </div>
                <div className="text-sm font-semibold text-foreground">{st.title}</div>
                <div className="text-[11px] text-muted-foreground">{st.hint}</div>
              </button>
            )
          })}
        </div>

        {/* Supported formats quick-glance row */}
        <div className="flex flex-wrap items-center justify-center gap-5 pt-1 text-xs text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <Database className="size-3.5 text-[var(--read)]" />
            SQL DDL
          </span>
          <span className="inline-flex items-center gap-1.5">
            <FileText className="size-3.5 text-[var(--guess)]" />
            PDF · DOCX · PPTX · MD · HTML · IMG
          </span>
          <span className="inline-flex items-center gap-1.5">
            <FileSpreadsheet className="size-3.5 text-[var(--read)]" />
            CSV · XLSX
          </span>
          <span className="inline-flex items-center gap-1.5">
            <GitFork className="size-3.5 text-[var(--human)]" />
            Graph JSON
          </span>
        </div>
      </div>
    </div>
  )
}
