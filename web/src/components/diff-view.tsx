import { ArrowLeftRight, ArrowRight, CheckCircle2, Download, Loader2, Search } from "lucide-react"
import { useEffect, useMemo, useState } from "react"

import { TemporalBadge } from "@/components/provenance"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import {
  api,
  HttpError,
  Unauthorized,
  type DiffEntityChange,
  type DiffFieldChange,
  type DiffJobsResponse,
  type Entity,
  type GraphDiff,
  type JobSummary,
  type Relation,
  type Result,
} from "@/lib/api"
import { cn } from "@/lib/utils"

type DiffFilter = "all" | "added" | "removed" | "changed"

function fmtVal(v: unknown): string {
  if (v === undefined || v === null) return "∅"
  if (typeof v === "string") return v
  return JSON.stringify(v)
}

function relKey(r: Relation): string {
  return `${r.type}\0${r.from}\0${r.to}\0${r.key ?? ""}\0${r.valid_from ?? ""}\0${r.valid_to ?? ""}`
}

function normalizeServerDiff(base: string, head: string, res: DiffJobsResponse): GraphDiff {
  const addedEntities = res.added_entities ?? []
  const removedEntities = res.removed_entities ?? []
  const changedEntities = (res.changed_entities ?? []).map((c) => ({
    ...c,
    changes: c.changes ?? [],
  }))
  const addedRelations = res.added_relations ?? []
  const removedRelations = res.removed_relations ?? []
  const names: Record<string, string> = {}
  for (const e of [...removedEntities, ...addedEntities]) {
    if (e.name) names[e.id] = e.name
  }
  for (const c of changedEntities) {
    if (c.name) names[c.id] = c.name
  }
  return {
    base_job: res.base_job_id || base,
    head_job: res.head_job_id || head,
    summary: {
      added_entities: res.summary?.added_entities ?? addedEntities.length,
      removed_entities: res.summary?.removed_entities ?? removedEntities.length,
      changed_entities: res.summary?.changed_entities ?? changedEntities.length,
      added_relations: res.summary?.added_relations ?? addedRelations.length,
      removed_relations: res.summary?.removed_relations ?? removedRelations.length,
    },
    names,
    added_entities: addedEntities,
    removed_entities: removedEntities,
    changed_entities: changedEntities,
    added_relations: addedRelations,
    removed_relations: removedRelations,
  }
}

function computeClientDiff(baseJob: string, headJob: string, base: Result, head: Result): GraphDiff {
  const names: Record<string, string> = {}
  const oldEnt = new Map<string, Entity>()
  for (const e of base.entities ?? []) {
    oldEnt.set(e.id, e)
    if (e.name) names[e.id] = e.name
  }
  const newEnt = new Map<string, Entity>()
  for (const e of head.entities ?? []) {
    newEnt.set(e.id, e)
    if (e.name) names[e.id] = e.name
  }

  const addedEntities: Entity[] = []
  const removedEntities: Entity[] = []
  const changedEntities: DiffEntityChange[] = []

  for (const [id, ne] of newEnt) {
    const oe = oldEnt.get(id)
    if (!oe) {
      addedEntities.push(ne)
      continue
    }
    const changes: DiffFieldChange[] = []
    if (oe.type !== ne.type) changes.push({ field: "type", before: oe.type, after: ne.type })
    if (oe.name !== ne.name) changes.push({ field: "name", before: oe.name, after: ne.name })
    const oldAliases = oe.aliases ?? []
    const newAliases = ne.aliases ?? []
    if (JSON.stringify(oldAliases) !== JSON.stringify(newAliases)) {
      changes.push({ field: "aliases", before: oldAliases, after: newAliases })
    }
    const oldAttrs = oe.attributes ?? {}
    const newAttrs = ne.attributes ?? {}
    const attrKeys = [...new Set([...Object.keys(oldAttrs), ...Object.keys(newAttrs)])].sort()
    for (const k of attrKeys) {
      if (JSON.stringify(oldAttrs[k]) !== JSON.stringify(newAttrs[k])) {
        changes.push({ field: `attr.${k}`, before: oldAttrs[k], after: newAttrs[k] })
      }
    }
    if (changes.length > 0) {
      changedEntities.push({ id, type: ne.type, name: ne.name, changes })
    }
  }
  for (const [id, oe] of oldEnt) {
    if (!newEnt.has(id)) removedEntities.push(oe)
  }

  const oldRel = new Map<string, Relation>()
  for (const r of base.relations ?? []) oldRel.set(relKey(r), r)
  const newRel = new Map<string, Relation>()
  for (const r of head.relations ?? []) newRel.set(relKey(r), r)

  const addedRelations: Relation[] = []
  const removedRelations: Relation[] = []
  for (const [k, nr] of newRel) if (!oldRel.has(k)) addedRelations.push(nr)
  for (const [k, or] of oldRel) if (!newRel.has(k)) removedRelations.push(or)

  addedEntities.sort((a, b) => a.id.localeCompare(b.id))
  removedEntities.sort((a, b) => a.id.localeCompare(b.id))
  changedEntities.sort((a, b) => a.id.localeCompare(b.id))
  addedRelations.sort((a, b) => relKey(a).localeCompare(relKey(b)))
  removedRelations.sort((a, b) => relKey(a).localeCompare(relKey(b)))

  return {
    base_job: baseJob,
    head_job: headJob,
    summary: {
      added_entities: addedEntities.length,
      removed_entities: removedEntities.length,
      changed_entities: changedEntities.length,
      added_relations: addedRelations.length,
      removed_relations: removedRelations.length,
    },
    names,
    added_entities: addedEntities,
    removed_entities: removedEntities,
    changed_entities: changedEntities,
    added_relations: addedRelations,
    removed_relations: removedRelations,
  }
}

async function fetchDiff(base: string, head: string): Promise<GraphDiff> {
  try {
    return normalizeServerDiff(base, head, await api.diffJobs(base, head))
  } catch (e) {
    const canFallback =
      (e instanceof HttpError && (e.status === 404 || e.status === 501)) ||
      // /v1 routes do not receive /ui session cookies when bearer auth is enabled.
      e instanceof Unauthorized
    if (!canFallback) throw e
  }

  try {
    return await api.diff(base, head)
  } catch (e) {
    if (e instanceof HttpError && (e.status === 404 || e.status === 501)) {
      const [baseGraph, headGraph] = await Promise.all([api.graph(base), api.graph(head)])
      return computeClientDiff(base, head, baseGraph.result, headGraph.result)
    }
    throw e
  }
}

export function DiffView({
  jobs,
  initialBase,
  initialHead,
  onAuth,
}: {
  jobs: JobSummary[]
  initialBase?: string
  initialHead?: string
  onAuth: () => void
}) {
  const succeeded = useMemo(() => jobs.filter((j) => j.job.state === "JOB_STATE_SUCCEEDED"), [jobs])
  const [base, setBase] = useState(() => initialBase || succeeded[1]?.job.id || succeeded[0]?.job.id || "")
  const [head, setHead] = useState(() => initialHead || succeeded[0]?.job.id || "")
  const [diff, setDiff] = useState<GraphDiff | null>(null)
  const [loading, setLoading] = useState(false)
  const [err, setErr] = useState("")
  const [filter, setFilter] = useState<DiffFilter>("all")
  const [query, setQuery] = useState("")

  useEffect(() => {
    if (!base && succeeded.length >= 2) setBase(succeeded[1].job.id)
    if (!head && succeeded.length >= 1) setHead(succeeded[0].job.id)
  }, [succeeded, base, head])

  useEffect(() => {
    if (!base || !head) return
    let cancelled = false
    setLoading(true)
    setErr("")
    fetchDiff(base, head)
      .then((res) => {
        if (!cancelled) setDiff(res)
      })
      .catch((e) => {
        if (cancelled) return
        if (e instanceof Unauthorized) return onAuth()
        setErr((e as Error).message)
        setDiff(null)
      })
      .finally(() => {
        if (!cancelled) setLoading(false)
      })
    return () => {
      cancelled = true
    }
  }, [base, head, onAuth])

  const exportDiff = () => {
    if (!diff) return
    const blob = new Blob([JSON.stringify(diff, null, 2)], { type: "application/json" })
    const url = URL.createObjectURL(blob)
    const a = document.createElement("a")
    a.href = url
    a.download = `alchemy-diff-${base.slice(0, 8)}-${head.slice(0, 8)}.json`
    a.click()
    URL.revokeObjectURL(url)
  }

  const labelFor = (s: JobSummary) => `${s.sources.join(", ") || s.job.id.slice(0, 8)} (${s.job.id.slice(0, 8)})`
  const nameOf = (id: string) => diff?.names?.[id] || id
  const q = query.trim().toLowerCase()

  const addedEntities = useMemo(
    () =>
      (diff?.added_entities ?? []).filter(
        (e) => !q || e.name.toLowerCase().includes(q) || e.type.toLowerCase().includes(q) || e.id.toLowerCase().includes(q),
      ),
    [diff, q],
  )
  const removedEntities = useMemo(
    () =>
      (diff?.removed_entities ?? []).filter(
        (e) => !q || e.name.toLowerCase().includes(q) || e.type.toLowerCase().includes(q) || e.id.toLowerCase().includes(q),
      ),
    [diff, q],
  )
  const changedEntities = useMemo(
    () =>
      (diff?.changed_entities ?? []).filter(
        (e) => !q || e.name.toLowerCase().includes(q) || e.type.toLowerCase().includes(q) || e.id.toLowerCase().includes(q),
      ),
    [diff, q],
  )
  const addedRelations = useMemo(
    () =>
      (diff?.added_relations ?? []).filter(
        (r) =>
          !q ||
          r.type.toLowerCase().includes(q) ||
          nameOf(r.from).toLowerCase().includes(q) ||
          nameOf(r.to).toLowerCase().includes(q) ||
          (r.valid_from ?? "").toLowerCase().includes(q) ||
          (r.valid_to ?? "").toLowerCase().includes(q),
      ),
    [diff, q],
  )
  const removedRelations = useMemo(
    () =>
      (diff?.removed_relations ?? []).filter(
        (r) =>
          !q ||
          r.type.toLowerCase().includes(q) ||
          nameOf(r.from).toLowerCase().includes(q) ||
          nameOf(r.to).toLowerCase().includes(q) ||
          (r.valid_from ?? "").toLowerCase().includes(q) ||
          (r.valid_to ?? "").toLowerCase().includes(q),
      ),
    [diff, q],
  )

  const totalChanges = diff
    ? diff.summary.added_entities +
      diff.summary.removed_entities +
      diff.summary.changed_entities +
      diff.summary.added_relations +
      diff.summary.removed_relations
    : 0

  if (succeeded.length < 2) {
    return (
      <div className="flex flex-1 items-center justify-center p-8 text-sm text-muted-foreground">
        Need at least 2 succeeded jobs to compare
      </div>
    )
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      {/* Selector Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b bg-card px-5 py-3">
        <div className="flex flex-wrap items-center gap-2">
          <Select value={base} onValueChange={setBase}>
            <SelectTrigger className="h-8 w-56 text-xs">
              <SelectValue placeholder="Base job" />
            </SelectTrigger>
            <SelectContent>
              {succeeded.map((s) => (
                <SelectItem key={s.job.id} value={s.job.id} className="text-xs">
                  {labelFor(s)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>

          <Button
            type="button"
            variant="ghost"
            size="icon"
            className="size-8 text-muted-foreground hover:text-foreground"
            onClick={() => {
              setBase(head)
              setHead(base)
            }}
            aria-label="Swap jobs"
          >
            <ArrowLeftRight className="size-3.5" />
          </Button>

          <Select value={head} onValueChange={setHead}>
            <SelectTrigger className="h-8 w-56 text-xs">
              <SelectValue placeholder="Head job" />
            </SelectTrigger>
            <SelectContent>
              {succeeded.map((s) => (
                <SelectItem key={s.job.id} value={s.job.id} className="text-xs">
                  {labelFor(s)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>

        <Button type="button" variant="outline" size="sm" disabled={!diff} onClick={exportDiff} className="h-8 gap-1.5 px-2.5 text-xs">
          <Download className="size-3.5" />
          Diff JSON
        </Button>
      </div>

      {/* Filter & summary bar */}
      {diff && (
        <div className="flex flex-wrap items-center justify-between gap-3 border-b bg-muted/25 px-5 py-2.5">
          <div className="flex flex-wrap items-center gap-1.5">
            {(
              [
                ["all", `All (${totalChanges})`],
                ["added", `+${diff.summary.added_entities + diff.summary.added_relations} Added`],
                ["removed", `−${diff.summary.removed_entities + diff.summary.removed_relations} Removed`],
                ["changed", `~${diff.summary.changed_entities} Changed`],
              ] as [DiffFilter, string][]
            ).map(([k, lbl]) => (
              <button
                key={k}
                type="button"
                onClick={() => setFilter(k)}
                className={cn(
                  "rounded-md border px-2.5 py-1 text-xs font-medium transition-colors",
                  filter === k
                    ? "border-foreground bg-foreground text-background"
                    : k === "added"
                      ? "border-emerald-200 bg-emerald-50/70 text-emerald-800 hover:bg-emerald-50"
                      : k === "removed"
                        ? "border-red-200 bg-red-50/70 text-red-800 hover:bg-red-50"
                        : k === "changed"
                          ? "border-amber-200 bg-amber-50/70 text-amber-800 hover:bg-amber-50"
                          : "border-border bg-card text-muted-foreground hover:text-foreground",
                )}
              >
                {lbl}
              </button>
            ))}
          </div>

          <div className="relative w-56">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" />
            <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Filter diff…" className="h-8 bg-card pl-8 text-xs" />
          </div>
        </div>
      )}

      {/* Body */}
      <ScrollArea className="min-h-0 flex-1">
        <div className="mx-auto grid max-w-4xl gap-4 p-5">
          {err && <p className="rounded-md border border-red-200 bg-red-50 p-3 text-xs text-red-700">{err}</p>}
          {loading ? (
            <div className="flex items-center justify-center py-16 text-muted-foreground">
              <Loader2 className="size-5 animate-spin" />
            </div>
          ) : diff && totalChanges === 0 ? (
            <div className="flex flex-col items-center justify-center gap-2 rounded-xl border bg-card py-16 text-center">
              <CheckCircle2 className="size-6 text-emerald-600" />
              <span className="text-sm font-medium text-foreground">Identical graphs</span>
            </div>
          ) : diff ? (
            <>
              {/* Added */}
              {(filter === "all" || filter === "added") && (addedEntities.length > 0 || addedRelations.length > 0) && (
                <section className="overflow-hidden rounded-lg border bg-card">
                  <div className="border-b bg-emerald-50/70 px-3.5 py-2 text-xs font-semibold text-emerald-800">
                    Added ({addedEntities.length + addedRelations.length})
                  </div>
                  <div className="divide-y">
                    {addedEntities.map((e) => (
                      <div key={e.id} className="flex items-center justify-between gap-2 border-l-2 border-emerald-500 px-3.5 py-2 text-xs">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className="font-mono font-bold text-emerald-600">+</span>
                          <span className="truncate font-medium text-foreground">{e.name}</span>
                          <span className="font-mono text-[10px] text-muted-foreground">{e.id}</span>
                        </div>
                        <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{e.type}</span>
                      </div>
                    ))}
                    {addedRelations.map((r, i) => (
                      <div key={i} className="flex flex-wrap items-center gap-2 border-l-2 border-emerald-500 px-3.5 py-2 text-xs">
                        <span className="font-mono font-bold text-emerald-600">+</span>
                        <span className="font-medium text-foreground">{nameOf(r.from)}</span>
                        <ArrowRight className="size-3 text-muted-foreground" />
                        <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-foreground">{r.type}</span>
                        <ArrowRight className="size-3 text-muted-foreground" />
                        <span className="font-medium text-foreground">{nameOf(r.to)}</span>
                        <TemporalBadge validFrom={r.valid_from} validTo={r.valid_to} className="ml-auto" />
                      </div>
                    ))}
                  </div>
                </section>
              )}

              {/* Changed */}
              {(filter === "all" || filter === "changed") && changedEntities.length > 0 && (
                <section className="overflow-hidden rounded-lg border bg-card">
                  <div className="border-b bg-amber-50/70 px-3.5 py-2 text-xs font-semibold text-amber-800">
                    Changed ({changedEntities.length})
                  </div>
                  <div className="divide-y">
                    {changedEntities.map((c) => (
                      <div key={c.id} className="grid gap-1.5 border-l-2 border-amber-500 px-3.5 py-2.5 text-xs">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex items-center gap-2">
                            <span className="font-mono font-bold text-amber-600">~</span>
                            <span className="font-medium text-foreground">{c.name}</span>
                            <span className="font-mono text-[10px] text-muted-foreground">{c.id}</span>
                          </div>
                          <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{c.type}</span>
                        </div>
                        <div className="grid gap-1 pl-4">
                          {(c.changes ?? []).length > 0
                            ? c.changes.map((ch) => (
                                <div key={ch.field} className="flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
                                  <span className="text-muted-foreground">{ch.field}:</span>
                                  <span className="rounded bg-red-50 px-1.5 py-0.5 text-red-700 line-through">{fmtVal(ch.before)}</span>
                                  <ArrowRight className="size-3 text-muted-foreground" />
                                  <span className="rounded bg-emerald-50 px-1.5 py-0.5 text-emerald-700">{fmtVal(ch.after)}</span>
                                </div>
                              ))
                            : (c.fields ?? []).map((f) => (
                                <div key={f} className="font-mono text-[11px] text-muted-foreground">
                                  {f}
                                </div>
                              ))}
                        </div>
                      </div>
                    ))}
                  </div>
                </section>
              )}

              {/* Removed */}
              {(filter === "all" || filter === "removed") && (removedEntities.length > 0 || removedRelations.length > 0) && (
                <section className="overflow-hidden rounded-lg border bg-card">
                  <div className="border-b bg-red-50/70 px-3.5 py-2 text-xs font-semibold text-red-800">
                    Removed ({removedEntities.length + removedRelations.length})
                  </div>
                  <div className="divide-y">
                    {removedEntities.map((e) => (
                      <div key={e.id} className="flex items-center justify-between gap-2 border-l-2 border-red-500 px-3.5 py-2 text-xs">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className="font-mono font-bold text-red-600">−</span>
                          <span className="truncate font-medium text-foreground line-through opacity-75">{e.name}</span>
                          <span className="font-mono text-[10px] text-muted-foreground">{e.id}</span>
                        </div>
                        <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">{e.type}</span>
                      </div>
                    ))}
                    {removedRelations.map((r, i) => (
                      <div key={i} className="flex flex-wrap items-center gap-2 border-l-2 border-red-500 px-3.5 py-2 text-xs opacity-75">
                        <span className="font-mono font-bold text-red-600">−</span>
                        <span className="font-medium text-foreground line-through">{nameOf(r.from)}</span>
                        <ArrowRight className="size-3 text-muted-foreground" />
                        <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-foreground">{r.type}</span>
                        <ArrowRight className="size-3 text-muted-foreground" />
                        <span className="font-medium text-foreground line-through">{nameOf(r.to)}</span>
                        <TemporalBadge validFrom={r.valid_from} validTo={r.valid_to} className="ml-auto" />
                      </div>
                    ))}
                  </div>
                </section>
              )}
            </>
          ) : null}
        </div>
      </ScrollArea>
    </div>
  )
}
