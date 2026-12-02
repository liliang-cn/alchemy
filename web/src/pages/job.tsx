import { Loader2 } from "lucide-react"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"

import { GraphView, type Mark, type Selection } from "@/components/graph-view"
import { AssertDialog, RecordPanel } from "@/components/record-panel"
import { ReviewPanel } from "@/components/review-panel"
import { Shell } from "@/components/shell"
import { StateBadge } from "@/components/state-badge"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { api, Unauthorized, type Counts, type Decision, type Findings, type Graph, type ReviewItem } from "@/lib/api"
import { fromFindings, fromResult, itemKeys, passageFor, recordOfEdge, recordOfItem, recordOfNode, termsOf } from "@/lib/graph"
import { cn } from "@/lib/utils"

const STOPPED = new Set(["JOB_STATE_NEEDS_REVIEW", "JOB_STATE_SUCCEEDED"])

export function JobPage({ id, onAuth }: { id: string; onAuth: () => void }) {
  const [graph, setGraph] = useState<Graph | null>(null)
  const [findings, setFindings] = useState<Findings | null>(null)
  const [err, setErr] = useState("")
  const [selection, setSelection] = useState<Selection>(null)
  const [itemId, setItemId] = useState<string | null>(null)
  const [tab, setTab] = useState<"review" | "record">("review")
  const timer = useRef(0)

  const load = useCallback(async () => {
    window.clearTimeout(timer.current)
    try {
      const g = await api.graph(id)
      setGraph(g)
      setErr("")
      if (STOPPED.has(g.job.state)) {
        setFindings(await api.findings(id).catch(() => null))
      } else if (g.job.state === "JOB_STATE_PENDING" || g.job.state === "JOB_STATE_RUNNING") {
        timer.current = window.setTimeout(load, 2000)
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

  const held = !!graph?.held
  const items = useMemo(() => findings?.items ?? [], [findings])
  const model = useMemo(() => {
    if (!graph) return { nodes: [], edges: [], chunks: [] }
    return held && findings ? fromFindings(findings) : fromResult(graph.result)
  }, [graph, findings, held])

  const names = useMemo(() => new Map(model.nodes.map((n) => [n.id, n.name])), [model])

  // Which item a node or edge belongs to, and how it was answered.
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

  // Open the first unanswered item once the queue arrives.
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
      if (res.state === "JOB_STATE_SUCCEEDED") {
        toast.success("Every item answered — the job is released")
        setItemId(null)
        load()
      }
    } catch (e) {
      if (e instanceof Unauthorized) return onAuth()
      toast.error((e as Error).message)
    }
  }

  const node = selection?.kind === "node" ? model.nodes.find((n) => n.id === selection.id) : undefined
  const edge = selection?.kind === "edge" ? model.edges.find((e) => e.id === selection.id) : undefined
  const rec = node ? recordOfNode(node) : edge ? recordOfEdge(edge) : current ? recordOfItem(current) : null
  const terms = termsOf(rec, names)
  const state = graph?.job.state
  const running = state === "JOB_STATE_PENDING" || state === "JOB_STATE_RUNNING"
  const counts = graph?.result.counts

  return (
    <Shell
      fill
      crumb={
        <>
          <span className="truncate font-mono text-sm">{id.slice(0, 12)}</span>
          {graph && <StateBadge state={graph.job.state} stage={graph.job.stage} />}
        </>
      }
      actions={<AssertDialog onAuth={onAuth} />}
    >
      {err && <p className="m-6 rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-700">{err}</p>}
      {graph?.job.error && <p className="mx-6 mt-4 rounded-md border border-red-200 bg-red-50 p-3 text-sm text-red-700">{graph.job.error}</p>}
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row lg:overflow-hidden">
        <section className="relative flex min-h-[60svh] flex-1 flex-col lg:min-h-0">
          {counts && <CountsBar counts={counts} />}
          <div className="relative min-h-0 flex-1">
            {!graph || running ? (
              <div className="absolute inset-0 flex flex-col items-center justify-center gap-2 text-sm text-muted-foreground">
                <Loader2 className="size-6 animate-spin" />
                {graph?.job.stage}
              </div>
            ) : model.nodes.length ? (
              <GraphView model={model} selection={selection} onSelect={select} marks={marks} />
            ) : (
              <div className="absolute inset-0 flex items-center justify-center text-sm text-muted-foreground">No records</div>
            )}
            <Legend />
          </div>
        </section>

        <aside className="flex w-full flex-col border-t bg-card lg:h-full lg:w-[440px] lg:border-t-0 lg:border-l">
          {items.length > 0 && (
            <div className="border-b px-4 pt-3">
              <Tabs value={tab} onValueChange={(v) => setTab(v as "review" | "record")}>
                <TabsList className="mb-3 w-full">
                  <TabsTrigger value="review">
                    Review
                    {findings && findings.items.some((i) => !i.answer?.verb) && (
                      <span className="ml-1 rounded-full bg-amber-100 px-1.5 text-[11px] text-amber-800">
                        {findings.items.filter((i) => !i.answer?.verb).length}
                      </span>
                    )}
                  </TabsTrigger>
                  <TabsTrigger value="record" disabled={!rec}>
                    Record
                  </TabsTrigger>
                </TabsList>
              </Tabs>
            </div>
          )}
          {items.length > 0 && tab === "review" ? (
            <ReviewPanel conflicts={graph?.result.conflicts ?? []} items={items} current={current} onPick={pick} onDecide={decide} names={names} terms={terms} />
          ) : rec ? (
            <ScrollArea className="min-h-0 flex-1">
              <RecordPanel
                rec={rec}
                node={node}
                edge={edge}
                passage={passageFor(model.chunks, rec.provenance) ?? (current ? current.passage : undefined)}
                terms={terms}
                names={names}
                onAuth={onAuth}
              />
            </ScrollArea>
          ) : (
            <p className="p-8 text-center text-sm text-muted-foreground">{graph ? "Select a node or edge" : ""}</p>
          )}
        </aside>
      </div>
    </Shell>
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
  ["chunks_empty", "chunks_empty"],
  ["chunks_unread", "chunks_unread", "text-red-700"],
]

function CountsBar({ counts }: { counts: Counts }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1 border-b bg-card px-5 py-2">
      {COUNT_KEYS.map(([k, l, tone]) => {
        const v = counts[k] ?? 0
        return (
          <div key={k} className="flex items-baseline gap-1.5">
            <span className={cn("text-sm font-semibold tabular-nums", v ? tone : "text-muted-foreground/60")}>{v}</span>
            <span className="text-[11px] text-muted-foreground">{l.replace("_", " ")}</span>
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
    <div className="pointer-events-auto absolute bottom-4 left-4 grid gap-1.5 rounded-lg border bg-card/95 px-3 py-2.5 text-xs shadow-sm backdrop-blur">
      {row("var(--read)", false, "read", "ddl · tabular · graph-import")}
      {row("var(--guess)", true, "inferred", "llm-extract")}
      {row("var(--human)", false, "stated", "human")}
    </div>
  )
}

