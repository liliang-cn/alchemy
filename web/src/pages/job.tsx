import {
  Activity,
  ArrowLeft,
  ArrowRight,
  Box,
  Crosshair,
  Download,
  GitCompareArrows,
  Maximize2,
  Network,
  Search,
  Sparkles,
  X,
  ZoomIn,
  ZoomOut,
} from "lucide-react"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"

import { AgentConnectDialog } from "@/components/agent-connect"
import { GraphView, type Mark, type Selection } from "@/components/graph-view"
import { GraphView3D, type GraphHandle } from "@/components/graph-view-3d"
import { LiveTimeline } from "@/components/live-timeline"
import { ProposalsPanel } from "@/components/proposals-panel"
import { AssertDialog, RecordPanel } from "@/components/record-panel"
import { ReviewPanel } from "@/components/review-panel"
import { Shell } from "@/components/shell"
import { StateBadge } from "@/components/state-badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, Unauthorized, type Counts, type Decision, type Findings, type Graph, type JobEvent, type ReviewItem } from "@/lib/api"
import { chunkFor, fromFindings, fromResult, itemKeys, recordOfEdge, recordOfItem, recordOfNode, termsOf, type Model } from "@/lib/graph"
import { cn } from "@/lib/utils"

const STOPPED = new Set(["JOB_STATE_NEEDS_REVIEW", "JOB_STATE_SUCCEEDED", "JOB_STATE_FAILED", "JOB_STATE_CANCELLED", "JOB_STATE_EXPIRED"])

export function JobDetailView({
  id,
  onAuth,
  onJobUpdated,
  onCompare,
  onUseOntology,
}: {
  id: string
  onAuth: () => void
  onJobUpdated?: () => void
  onCompare?: (jobId: string) => void
  onUseOntology?: (nextOntology: string) => void
}) {
  const [graph, setGraph] = useState<Graph | null>(null)
  const [findings, setFindings] = useState<Findings | null>(null)
  const [events, setEvents] = useState<JobEvent[]>([])
  const [err, setErr] = useState("")
  const [selection, setSelection] = useState<Selection>(null)
  const [itemId, setItemId] = useState<string | null>(null)
  const [tab, setTab] = useState<"review" | "record" | "proposals" | "live">("review")
  const [viewMode, setViewMode] = useState<"3d" | "2d">(() => (localStorage.getItem("alchemy.viewMode") === "2d" ? "2d" : "3d"))
  const [focusNeighbors, setFocusNeighbors] = useState(false)
  const [activeTypes, setActiveTypes] = useState<Set<string>>(() => new Set())
  const [exploreQuery, setExploreQuery] = useState("")
  const [exploreOpen, setExploreOpen] = useState(false)
  const [sidebarQuery, setSidebarQuery] = useState("")

  const graphRef = useRef<GraphHandle>(null)
  const timer = useRef(0)

  // Reset per-job transient state when switching jobs inline.
  useEffect(() => {
    setGraph(null)
    setFindings(null)
    setEvents([])
    setErr("")
    setSelection(null)
    setItemId(null)
    setTab("review")
    setFocusNeighbors(false)
    setActiveTypes(new Set())
    setExploreQuery("")
    setSidebarQuery("")
  }, [id])

  useEffect(() => {
    localStorage.setItem("alchemy.viewMode", viewMode)
  }, [viewMode])

  // Keyboard shortcuts when focus is outside form inputs: Esc clears selection, 3/2 switches 3D/2D.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (e.target as HTMLElement | null)?.isContentEditable) return
      if (e.key === "Escape") {
        setSelection(null)
      } else if (e.key === "3" && !e.metaKey && !e.ctrlKey && !e.altKey) {
        setViewMode("3d")
      } else if (e.key === "2" && !e.metaKey && !e.ctrlKey && !e.altKey) {
        setViewMode("2d")
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  const load = useCallback(async () => {
    window.clearTimeout(timer.current)
    try {
      const g = await api.graph(id)
      setGraph(g)
      setErr("")
      if (g.job.state === "JOB_STATE_NEEDS_REVIEW" || g.job.state === "JOB_STATE_SUCCEEDED") {
        setFindings(await api.findings(id).catch(() => null))
      } else if (g.job.state === "JOB_STATE_PENDING" || g.job.state === "JOB_STATE_RUNNING") {
        timer.current = window.setTimeout(load, 5000)
      }
    } catch (e) {
      if (e instanceof Unauthorized) return onAuth()
      setErr((e as Error).message)
    }
  }, [id, onAuth])

  useEffect(() => {
    load()
    return () => window.clearTimeout(timer.current)
  }, [load])

  useEffect(() => {
    const close = api.watchEvents(
      id,
      (ev) => {
        setEvents((prev) => [...prev.slice(-199), ev])
        if (ev.state && STOPPED.has(ev.state)) {
          void load()
          onJobUpdated?.()
        }
      },
      () => {
        void load()
      },
    )
    return close
  }, [id, load, onJobUpdated])

  const held = !!graph?.held
  const items = useMemo(() => findings?.items ?? [], [findings])
  const model = useMemo(() => {
    if (!graph) return { nodes: [], edges: [], chunks: [] }
    return held && findings ? fromFindings(findings) : fromResult(graph.result)
  }, [graph, findings, held])

  const names = useMemo(() => new Map(model.nodes.map((n) => [n.id, n.name])), [model])

  const typeCounts = useMemo(() => {
    const m = new Map<string, number>()
    for (const n of model.nodes) {
      const t = n.type || "untyped"
      m.set(t, (m.get(t) ?? 0) + 1)
    }
    return [...m.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
  }, [model.nodes])

  const byKey = useMemo(() => {
    const m = new Map<string, ReviewItem>()
    for (const it of items) for (const k of itemKeys(it)) if (!m.has(k)) m.set(k, it)
    return m
  }, [items])

  const marks = useMemo(() => {
    const m = new Map<string, Mark>()
    for (const [k, it] of byKey) {
      const v = it.answer?.verb
      m.set(k, !v ? "open" : v === "REVIEW_VERB_REJECT" ? "rejected" : v === "REVIEW_VERB_EDIT" ? "edited" : "accepted")
    }
    return m
  }, [byKey])

  const current = items.find((i) => i.id === itemId) ?? null

  useEffect(() => {
    if (!itemId && items.length) {
      const first = items.find((i) => !i.answer?.verb) ?? items[0]
      pick(first)
    }
  }, [items])

  const pick = (it: ReviewItem) => {
    setItemId(it.id)
    setTab("review")
    const r = recordOfItem(it)
    if (r) setSelection(r.kind === "entity" ? { kind: "node", id: r.id } : { kind: "edge", id: r.identity })
  }

  const select = (s: Selection) => {
    setSelection(s)
    if (!s) return
    const it = byKey.get(s.id)
    if (it) {
      setItemId(it.id)
      setTab("review")
    } else {
      setTab("record")
    }
  }

  const focusAndSelectNode = (nodeId: string) => {
    select({ kind: "node", id: nodeId })
    graphRef.current?.focusNode(nodeId)
    setExploreOpen(false)
    setExploreQuery("")
  }

  const toggleType = (t: string) => {
    setActiveTypes((prev) => {
      const next = new Set(prev)
      if (next.has(t)) next.delete(t)
      else next.add(t)
      return next
    })
  }

  const exportJSON = () => {
    if (!graph) return
    const blob = new Blob([JSON.stringify(graph.result, null, 2)], { type: "application/json" })
    const url = URL.createObjectURL(blob)
    const a = document.createElement("a")
    a.href = url
    a.download = `alchemy-${id.slice(0, 12)}.json`
    a.click()
    URL.revokeObjectURL(url)
  }

  const decide = async (d: Decision) => {
    try {
      const res = await api.decide(id, [d])
      if (res.rejected?.length) {
        toast.error(res.rejected[0].reason)
        return
      }
      const f = await api.findings(id)
      setFindings(f)
      const after = f.items.findIndex((i) => i.id === d.item_id)
      const nextOpen = [...f.items.slice(after + 1), ...f.items.slice(0, after)].find((i) => !i.answer?.verb)
      if (nextOpen) pick(nextOpen)
      onJobUpdated?.()
      if (res.state === "JOB_STATE_SUCCEEDED") {
        toast.success("Every item answered — job released")
        setItemId(null)
        load()
      }
    } catch (e) {
      if (e instanceof Unauthorized) return onAuth()
      toast.error((e as Error).message)
    }
  }

  const exploreMatches = useMemo(() => {
    const q = exploreQuery.trim().toLowerCase()
    if (!q) return []
    return model.nodes
      .filter((n) => n.name.toLowerCase().includes(q) || n.type.toLowerCase().includes(q))
      .slice(0, 8)
  }, [exploreQuery, model.nodes])

  const node = selection?.kind === "node" ? model.nodes.find((n) => n.id === selection.id) : undefined
  const edge = selection?.kind === "edge" ? model.edges.find((e) => e.id === selection.id) : undefined
  const rec = node ? recordOfNode(node) : edge ? recordOfEdge(edge) : current ? recordOfItem(current) : null
  const recChunk = chunkFor(model.chunks, rec?.provenance)
  const terms = termsOf(rec, names)

  const latestEvent = events[events.length - 1]
  const state = latestEvent?.state && !STOPPED.has(graph?.job.state ?? "") ? latestEvent.state : graph?.job.state
  const stage = latestEvent?.stage || graph?.job.stage
  const running = !graph || state === "JOB_STATE_PENDING" || state === "JOB_STATE_RUNNING"
  const counts = graph?.result.counts ?? latestEvent?.counts
  const proposals = graph?.result.proposals ?? []

  const effectiveTab = items.length === 0 && tab === "review" ? "record" : proposals.length === 0 && tab === "proposals" ? "record" : tab

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Sub-header for the selected job */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b bg-card px-4 py-2">
        <div className="flex min-w-0 items-center gap-2.5">
          <span className="truncate font-mono text-xs font-medium text-foreground">{id.slice(0, 12)}</span>
          {state && <StateBadge state={state} stage={stage} />}
        </div>
        <div className="flex items-center gap-1.5">
          {graph && !running && state === "JOB_STATE_SUCCEEDED" && <AgentConnectDialog jobId={id} />}
          {graph && !running && onCompare && state === "JOB_STATE_SUCCEEDED" && (
            <Button variant="outline" size="sm" className="h-7 gap-1.5 px-2.5 text-xs" onClick={() => onCompare(id)}>
              <GitCompareArrows className="size-3.5" />
              Compare
            </Button>
          )}
          {graph && !running && (
            <Button variant="outline" size="sm" className="h-7 gap-1.5 px-2.5 text-xs" onClick={exportJSON}>
              <Download className="size-3.5" />
              JSON
            </Button>
          )}
          <AssertDialog onAuth={onAuth} />
        </div>
      </div>

      {err && <p className="m-4 rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-700">{err}</p>}
      {graph?.job.error && <p className="mx-4 mt-3 rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-700">{graph.job.error}</p>}

      <div className="flex min-h-0 flex-1 flex-col xl:flex-row xl:overflow-hidden">
        {/* Main LiveView canvas */}
        <section className="relative flex min-h-[55svh] flex-1 flex-col bg-muted/20 xl:min-h-0">
          {counts && <CountsBar counts={counts} />}

          {/* Type filter strip */}
          {!running && typeCounts.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 border-b bg-background/90 px-4 py-1.5">
              {typeCounts.map(([t, cnt]) => {
                const active = activeTypes.has(t)
                return (
                  <button
                    key={t}
                    type="button"
                    onClick={() => toggleType(t)}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-[11px] font-medium transition-colors",
                      active
                        ? "border-foreground bg-foreground text-background"
                        : "border-border bg-card text-muted-foreground hover:border-foreground/30 hover:text-foreground",
                    )}
                  >
                    <span>{t}</span>
                    <span className="font-mono text-[10px] opacity-75">{cnt}</span>
                  </button>
                )
              })}
              {activeTypes.size > 0 && (
                <button
                  type="button"
                  onClick={() => setActiveTypes(new Set())}
                  className="ml-1 text-[11px] font-medium text-muted-foreground hover:text-foreground"
                >
                  Clear
                </button>
              )}
            </div>
          )}

          <div className="relative min-h-0 flex-1">
            {running ? (
              <LiveTimeline events={events} state={state} stage={stage} />
            ) : model.nodes.length ? (
              viewMode === "3d" ? (
                <GraphView3D
                  key={id}
                  ref={graphRef}
                  model={model}
                  selection={selection}
                  onSelect={select}
                  marks={marks}
                  activeTypes={activeTypes}
                  focusNeighbors={focusNeighbors}
                />
              ) : (
                <GraphView
                  key={id}
                  ref={graphRef}
                  model={model}
                  selection={selection}
                  onSelect={select}
                  marks={marks}
                  activeTypes={activeTypes}
                  focusNeighbors={focusNeighbors}
                />
              )
            ) : (
              <div className="absolute inset-0 flex items-center justify-center text-sm text-muted-foreground">No records</div>
            )}

            {/* Floating Explore search bar */}
            {!running && model.nodes.length > 0 && (
              <div className="pointer-events-auto absolute top-3 left-3 z-10 w-64">
                <div className="relative">
                  <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
                  <Input
                    value={exploreQuery}
                    onFocus={() => setExploreOpen(true)}
                    onBlur={() => window.setTimeout(() => setExploreOpen(false), 150)}
                    onChange={(e) => {
                      setExploreQuery(e.target.value)
                      setExploreOpen(true)
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "Enter" && exploreMatches.length > 0) {
                        e.preventDefault()
                        focusAndSelectNode(exploreMatches[0].id)
                      }
                    }}
                    placeholder="Find node to focus…"
                    className="h-8 bg-card/95 pr-7 pl-8 text-xs shadow-xs backdrop-blur"
                  />
                  {exploreQuery && (
                    <button
                      type="button"
                      onClick={() => setExploreQuery("")}
                      className="absolute top-1/2 right-2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                    >
                      <X className="size-3.5" />
                    </button>
                  )}
                </div>
                {exploreOpen && exploreMatches.length > 0 && (
                  <div className="mt-1 overflow-hidden rounded-lg border bg-card/98 shadow-md backdrop-blur">
                    {exploreMatches.map((n) => (
                      <button
                        key={n.id}
                        type="button"
                        onMouseDown={(e) => e.preventDefault()}
                        onClick={() => focusAndSelectNode(n.id)}
                        className="flex w-full items-center justify-between gap-2 px-3 py-1.5 text-left text-xs hover:bg-muted"
                      >
                        <span className="truncate font-medium text-foreground">{n.name}</span>
                        <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{n.type}</span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            )}

            {/* Floating LiveView controls */}
            {!running && model.nodes.length > 0 && (
              <div className="pointer-events-auto absolute top-3 right-3 z-10 flex items-center gap-1.5">
                <div className="inline-flex rounded-lg border bg-card/95 p-0.5 shadow-xs backdrop-blur">
                  <button
                    type="button"
                    onClick={() => setViewMode("3d")}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors",
                      viewMode === "3d" ? "bg-foreground text-background" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    <Box className="size-3.5" />
                    3D
                  </button>
                  <button
                    type="button"
                    onClick={() => setViewMode("2d")}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-md px-2 py-1 text-xs font-medium transition-colors",
                      viewMode === "2d" ? "bg-foreground text-background" : "text-muted-foreground hover:text-foreground",
                    )}
                  >
                    <Network className="size-3.5" />
                    2D
                  </button>
                </div>

                <Tooltip>
                  <TooltipTrigger asChild>
                    <Button
                      type="button"
                      variant={focusNeighbors ? "default" : "outline"}
                      size="sm"
                      disabled={!selection}
                      onClick={() => setFocusNeighbors((v) => !v)}
                      className={cn("h-8 gap-1 px-2.5 text-xs shadow-xs backdrop-blur", !focusNeighbors && "bg-card/95")}
                    >
                      <Crosshair className="size-3.5" />
                      1-hop
                    </Button>
                  </TooltipTrigger>
                  <TooltipContent>Isolate selected node neighborhood</TooltipContent>
                </Tooltip>

                <div className="inline-flex items-center rounded-lg border bg-card/95 p-0.5 shadow-xs backdrop-blur">
                  <Button type="button" variant="ghost" size="icon" className="size-7" onClick={() => graphRef.current?.zoomIn()} aria-label="Zoom in">
                    <ZoomIn className="size-3.5" />
                  </Button>
                  <Button type="button" variant="ghost" size="icon" className="size-7" onClick={() => graphRef.current?.zoomOut()} aria-label="Zoom out">
                    <ZoomOut className="size-3.5" />
                  </Button>
                  <Button type="button" variant="ghost" size="icon" className="size-7" onClick={() => graphRef.current?.fit()} aria-label="Fit view">
                    <Maximize2 className="size-3.5" />
                  </Button>
                </div>
              </div>
            )}

            {!running && <Legend />}
          </div>
        </section>

        {/* Right inspector / review / live panel */}
        <aside className="flex w-full shrink-0 flex-col border-t bg-card xl:h-full xl:w-[390px] xl:border-t-0 xl:border-l">
          <div className="border-b px-4 pt-3">
            <Tabs value={effectiveTab} onValueChange={(v) => setTab(v as "review" | "record" | "proposals" | "live")}>
              <TabsList className="mb-3 w-full">
                {items.length > 0 && (
                  <TabsTrigger value="review">
                    Review
                    {findings && findings.items.some((i) => !i.answer?.verb) && (
                      <span className="ml-1 rounded-full bg-amber-100 px-1.5 text-[11px] text-amber-800">
                        {findings.items.filter((i) => !i.answer?.verb).length}
                      </span>
                    )}
                  </TabsTrigger>
                )}
                <TabsTrigger value="record">{rec ? "Record" : "Index"}</TabsTrigger>
                {proposals.length > 0 && (
                  <TabsTrigger value="proposals" className="gap-1">
                    <Sparkles className="size-3" />
                    Proposals
                    <span className="rounded-full bg-[var(--read)]/15 px-1.5 font-mono text-[10px] text-[var(--read)]">{proposals.length}</span>
                  </TabsTrigger>
                )}
                <TabsTrigger value="live" className="gap-1">
                  <Activity className="size-3" />
                  Live
                  {events.length > 0 && <span className="font-mono text-[10px] opacity-70">({events.length})</span>}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          </div>

          {effectiveTab === "live" ? (
            <LiveTimeline events={events} state={state} stage={stage} compact />
          ) : effectiveTab === "proposals" && proposals.length > 0 ? (
            <ProposalsPanel proposals={proposals} onAuth={onAuth} onUseOntology={onUseOntology} />
          ) : effectiveTab === "review" && items.length > 0 ? (
            <ReviewPanel
              conflicts={graph?.result.conflicts ?? []}
              chunks={model.chunks}
              relations={graph?.result.relations ?? []}
              items={items}
              current={current}
              onPick={pick}
              onDecide={decide}
              names={names}
              terms={terms}
            />
          ) : rec ? (
            <div className="flex min-h-0 flex-1 flex-col">
              <div className="flex items-center justify-between border-b px-4 py-2">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 gap-1.5 px-2 text-xs text-muted-foreground hover:text-foreground"
                  onClick={() => setSelection(null)}
                >
                  <ArrowLeft className="size-3.5" />
                  All records
                </Button>
                {selection?.kind === "node" && (
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="h-7 gap-1.5 px-2 text-xs text-muted-foreground hover:text-foreground"
                    onClick={() => graphRef.current?.focusNode(selection.id)}
                  >
                    <Crosshair className="size-3.5" />
                    Focus
                  </Button>
                )}
              </div>
              <ScrollArea className="min-h-0 flex-1">
                <RecordPanel
                  rec={rec}
                  node={node}
                  edge={edge}
                  passage={recChunk?.text ?? (current ? current.passage : undefined)}
                  locator={recChunk?.locator}
                  terms={terms}
                  names={names}
                  onAuth={onAuth}
                />
              </ScrollArea>
            </div>
          ) : graph ? (
            <IndexPanel
              model={model}
              names={names}
              query={sidebarQuery}
              onQuery={setSidebarQuery}
              onSelect={(s) => {
                select(s)
                if (s?.kind === "node") graphRef.current?.focusNode(s.id)
              }}
            />
          ) : null}
        </aside>
      </div>
    </div>
  )
}

export function JobPage({ id, onAuth }: { id: string; onAuth: () => void }) {
  return (
    <Shell fill>
      <JobDetailView id={id} onAuth={onAuth} />
    </Shell>
  )
}

function IndexPanel({
  model,
  names,
  query,
  onQuery,
  onSelect,
}: {
  model: Model
  names: Map<string, string>
  query: string
  onQuery: (q: string) => void
  onSelect: (s: Selection) => void
}) {
  const q = query.trim().toLowerCase()
  const nodes = useMemo(
    () => (q ? model.nodes.filter((n) => n.name.toLowerCase().includes(q) || n.type.toLowerCase().includes(q)) : model.nodes),
    [model.nodes, q],
  )
  const edges = useMemo(
    () =>
      q
        ? model.edges.filter(
            (e) =>
              e.type.toLowerCase().includes(q) ||
              (names.get(e.from) ?? e.from).toLowerCase().includes(q) ||
              (names.get(e.to) ?? e.to).toLowerCase().includes(q),
          )
        : model.edges,
    [model.edges, names, q],
  )

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="border-b p-3">
        <div className="relative">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
          <Input value={query} onChange={(e) => onQuery(e.target.value)} placeholder="Filter entities and relations…" className="h-8 pl-8 text-xs" />
        </div>
      </div>

      <ScrollArea className="min-h-0 flex-1">
        <div className="grid gap-4 p-3">
          <div>
            <div className="mb-1.5 px-1 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">Entities ({nodes.length})</div>
            <div className="grid gap-1">
              {nodes.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  onClick={() => onSelect({ kind: "node", id: n.id })}
                  className="flex items-center justify-between gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors hover:bg-muted"
                >
                  <span className="truncate font-medium text-foreground">{n.name}</span>
                  <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{n.type}</span>
                </button>
              ))}
            </div>
          </div>

          {edges.length > 0 && (
            <div>
              <div className="mb-1.5 px-1 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">Relations ({edges.length})</div>
              <div className="grid gap-1">
                {edges.map((e) => (
                  <button
                    key={e.id}
                    type="button"
                    onClick={() => onSelect({ kind: "edge", id: e.id })}
                    className="flex items-center gap-1.5 rounded-md px-2.5 py-1.5 text-left text-xs transition-colors hover:bg-muted"
                  >
                    <span className="truncate font-medium text-foreground">{names.get(e.from) ?? e.from}</span>
                    <ArrowRight className="size-3 shrink-0 text-muted-foreground" />
                    <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{e.type}</span>
                    <ArrowRight className="size-3 shrink-0 text-muted-foreground" />
                    <span className="truncate font-medium text-foreground">{names.get(e.to) ?? e.to}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </ScrollArea>
    </div>
  )
}

const COUNT_KEYS: [keyof Counts, string, string?][] = [
  ["entities", "entities"],
  ["relations", "relations"],
  ["deterministic", "deterministic", "text-[var(--read)]"],
  ["inferred", "inferred", "text-[var(--guess)]"],
  ["violations", "violations", "text-red-700"],
  ["conflicts", "conflicts", "text-red-700"],
  ["duplicates", "duplicates", "text-violet-700"],
  ["guesses", "guesses", "text-orange-700"],
  ["chunks_empty", "chunks empty"],
  ["chunks_unread", "chunks unread", "text-red-700"],
]

function CountsBar({ counts }: { counts: Counts }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 border-b bg-card px-4 py-2">
      {COUNT_KEYS.map(([k, l, tone]) => {
        const v = counts[k] ?? 0
        return (
          <div key={k} className="flex items-baseline gap-1.5">
            <span className={cn("text-sm font-semibold tabular-nums", v ? tone : "text-muted-foreground/50")}>{v}</span>
            <span className="text-[11px] text-muted-foreground">{l}</span>
          </div>
        )
      })}
    </div>
  )
}

function Legend() {
  const row = (color: string, dashed: boolean, l: string, tip: string) => (
    <Tooltip>
      <TooltipTrigger asChild>
        <div className="flex items-center gap-2">
          <span className="inline-block size-3 rounded-full border-2 bg-card" style={{ borderColor: color, borderStyle: dashed ? "dashed" : "solid" }} />
          {l}
        </div>
      </TooltipTrigger>
      <TooltipContent side="right">{tip}</TooltipContent>
    </Tooltip>
  )
  return (
    <div className="pointer-events-auto absolute bottom-4 left-4 grid gap-1.5 rounded-lg border bg-card/95 px-3 py-2.5 text-xs shadow-xs backdrop-blur">
      {row("var(--read)", false, "read", "ddl · tabular · graph-import")}
      {row("var(--guess)", true, "inferred", "llm-extract")}
      {row("var(--human)", false, "stated", "human")}
    </div>
  )
}
