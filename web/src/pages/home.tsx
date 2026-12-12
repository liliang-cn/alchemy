import {
  ChevronDown,
  ChevronRight,
  Database,
  FileCode2,
  FileSpreadsheet,
  FileText,
  FileUp,
  GitCompareArrows,
  GitFork,
  Loader2,
  PanelLeftClose,
  PanelLeftOpen,
  Play,
  Plus,
  RefreshCw,
  Sparkles,
  Upload,
  X,
} from "lucide-react"
import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"

import { DiffView } from "@/components/diff-view"
import { OntologyEditor } from "@/components/ontology-editor"
import { Shell } from "@/components/shell"
import { StateBadge } from "@/components/state-badge"
import { WelcomeStage } from "@/components/welcome-stage"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Progress } from "@/components/ui/progress"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Textarea } from "@/components/ui/textarea"
import { api, Unauthorized, type CreateJob, type JobSummary } from "@/lib/api"
import {
  DEFAULT_ONTOLOGY,
  guessKind,
  MODEL_PRESETS,
  ONTOLOGY_PRESETS,
  QUICK_SAMPLES,
  SOURCE_KINDS,
  type SampleSpec,
  type SourceKind,
} from "@/lib/presets"
import { cn } from "@/lib/utils"
import { JobDetailView } from "@/pages/job"

const KIND_ICON: Record<SourceKind, typeof FileText> = {
  SOURCE_KIND_DDL: Database,
  SOURCE_KIND_DOCUMENT: FileText,
  SOURCE_KIND_TABULAR: FileSpreadsheet,
  SOURCE_KIND_GRAPH: GitFork,
}

const when = (iso?: string) => {
  if (!iso) return ""
  const d = new Date(iso)
  const mins = Math.round((Date.now() - d.getTime()) / 60000)
  if (mins < 1) return "just now"
  if (mins < 60) return `${mins}m ago`
  const hrs = Math.round(mins / 60)
  if (hrs < 24) return `${hrs}h ago`
  return d.toLocaleDateString()
}

const fmtSize = (n: number) => (n < 1024 ? `${n} B` : n < 1048576 ? `${(n / 1024).toFixed(1)} KB` : `${(n / 1048576).toFixed(1)} MB`)

const stored = (k: string, d: string) => localStorage.getItem(`alchemy.${k}`) ?? d

type JobFilter = "all" | "review" | "done" | "failed"
type ActiveView = { kind: "welcome" } | { kind: "new"; ontologyOverride?: string } | { kind: "diff"; base?: string; head?: string } | { kind: "job"; id: string }

function parseLocation(): ActiveView {
  const m = /^\/ui\/jobs\/([^/]+)\/?$/.exec(location.pathname)
  return m ? { kind: "job", id: decodeURIComponent(m[1]) } : { kind: "welcome" }
}

export function Home({ onAuth, initialJobId = "" }: { onAuth: () => void; initialJobId?: string }) {
  const [view, setView] = useState<ActiveView>(() => (initialJobId ? { kind: "job", id: initialJobId } : { kind: "welcome" }))
  const [jobs, setJobs] = useState<JobSummary[] | null>(null)
  const [err, setErr] = useState("")
  const [filter, setFilter] = useState<JobFilter>("all")
  const [sidebarOpen, setSidebarOpen] = useState(() => stored("sidebar", "1") !== "0")
  const [demoBusy, setDemoBusy] = useState(false)
  const timer = useRef<number>(0)

  const toggleSidebar = useCallback(() => {
    setSidebarOpen((open) => {
      const next = !open
      localStorage.setItem("alchemy.sidebar", next ? "1" : "0")
      return next
    })
  }, [])

  const navigate = useCallback((next: ActiveView) => {
    setView(next)
    const targetPath = next.kind === "job" ? `/ui/jobs/${encodeURIComponent(next.id)}` : "/ui/"
    if (location.pathname !== targetPath) {
      window.history.pushState(null, "", targetPath)
    }
  }, [])

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "b") {
        e.preventDefault()
        toggleSidebar()
        return
      }
      const tag = (e.target as HTMLElement | null)?.tagName
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || (e.target as HTMLElement | null)?.isContentEditable) return
      if (!e.metaKey && !e.ctrlKey && !e.altKey && e.key.toLowerCase() === "n") {
        e.preventDefault()
        navigate({ kind: "new" })
      }
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [toggleSidebar, navigate])

  useEffect(() => {
    const onPop = () => setView(parseLocation())
    window.addEventListener("popstate", onPop)
    return () => window.removeEventListener("popstate", onPop)
  }, [])

  const load = useCallback(async () => {
    window.clearTimeout(timer.current)
    try {
      const js = await api.jobs()
      setJobs(js)
      setErr("")
      const busy = js.some((s) => s.job.state === "JOB_STATE_PENDING" || s.job.state === "JOB_STATE_RUNNING")
      timer.current = window.setTimeout(load, busy ? 2000 : 15000)
    } catch (e) {
      if (e instanceof Unauthorized) return onAuth()
      setErr((e as Error).message)
    }
  }, [onAuth])

  useEffect(() => {
    load()
    return () => window.clearTimeout(timer.current)
  }, [load])

  const filtered = useMemo(() => {
    if (!jobs) return []
    switch (filter) {
      case "review":
        return jobs.filter((j) => j.job.state === "JOB_STATE_NEEDS_REVIEW")
      case "done":
        return jobs.filter((j) => j.job.state === "JOB_STATE_SUCCEEDED")
      case "failed":
        return jobs.filter((j) => j.job.state === "JOB_STATE_FAILED")
      default:
        return jobs
    }
  }, [jobs, filter])

  const reviewCount = useMemo(() => (jobs ?? []).filter((j) => j.job.state === "JOB_STATE_NEEDS_REVIEW").length, [jobs])
  const succeededCount = useMemo(() => (jobs ?? []).filter((j) => j.job.state === "JOB_STATE_SUCCEEDED").length, [jobs])

  const runInstantDemo = async (sample: SampleSpec) => {
    setDemoBusy(true)
    try {
      const mime = sample.filename.endsWith(".json") ? "application/json" : "application/sql"
      const file = new File([sample.content], sample.filename, { type: mime })
      const up = await api.upload(file, sample.kind)
      const part = SOURCE_KINDS.find((k) => k.value === sample.kind)?.part
      const job = await api.create({ source_ids: [up.id], ...(part ? { part } : {}) })
      await load()
      navigate({ kind: "job", id: job.id })
    } catch (x) {
      if (x instanceof Unauthorized) return onAuth()
      toast.error((x as Error).message)
    } finally {
      setDemoBusy(false)
    }
  }

  return (
    <Shell
      fill
      onHome={() => navigate({ kind: "welcome" })}
      leading={
        <Button
          type="button"
          variant="ghost"
          size="icon"
          onClick={toggleSidebar}
          title={sidebarOpen ? "Collapse sidebar (⌘B)" : "Expand sidebar (⌘B)"}
          aria-label={sidebarOpen ? "Collapse sidebar" : "Expand sidebar"}
          className="size-8 text-muted-foreground hover:text-foreground"
        >
          {sidebarOpen ? <PanelLeftClose className="size-4" /> : <PanelLeftOpen className="size-4" />}
        </Button>
      }
      actions={
        !sidebarOpen ? (
          <Button
            type="button"
            variant={view.kind === "new" ? "default" : "outline"}
            size="sm"
            onClick={() => navigate({ kind: "new" })}
            className="h-8 gap-1.5 px-2.5 text-xs"
          >
            <Plus className="size-3.5" />
            New job
          </Button>
        ) : undefined
      }
    >
      <div className="flex min-h-0 flex-1 flex-col lg:flex-row lg:overflow-hidden">
        {/* Left sidebar: collapsible New job button + Jobs list */}
        <aside
          className={cn(
            "flex shrink-0 flex-col overflow-hidden bg-muted/35 transition-[width,opacity] duration-200 ease-out lg:h-full",
            sidebarOpen
              ? "w-full border-b opacity-100 lg:w-[320px] lg:border-r lg:border-b-0"
              : "h-0 w-0 border-0 opacity-0 lg:h-full lg:w-0",
          )}
          aria-hidden={!sidebarOpen}
        >
          <div className="flex min-h-0 flex-1 flex-col lg:w-[320px]">
          {/* Primary actions above Jobs list */}
          <div className="flex items-center gap-1.5 border-b p-3">
            <Button
              type="button"
              variant={view.kind === "new" ? "default" : "outline"}
              onClick={() => navigate({ kind: "new" })}
              title="New job (N)"
              className={cn(
                "h-9 flex-1 justify-center gap-2 text-xs font-medium",
                view.kind === "new"
                  ? "bg-foreground text-background hover:bg-foreground/90"
                  : "bg-card text-foreground hover:bg-background",
              )}
            >
              <Plus className="size-3.5" />
              New job
            </Button>
            <Button
              type="button"
              variant={view.kind === "diff" ? "default" : "outline"}
              disabled={succeededCount < 2}
              onClick={() => navigate({ kind: "diff" })}
              title="Compare two jobs"
              className={cn(
                "h-9 gap-1.5 px-2.5 text-xs font-medium",
                view.kind === "diff"
                  ? "bg-foreground text-background hover:bg-foreground/90"
                  : "bg-card text-foreground hover:bg-background",
              )}
            >
              <GitCompareArrows className="size-3.5" />
              Diff
            </Button>
          </div>

          <div className="flex items-center justify-between border-b px-4 py-2.5">
            <div className="flex items-center gap-2">
              <h2 className="text-xs font-semibold tracking-wide text-muted-foreground uppercase">Jobs</h2>
              <span className="rounded-full bg-secondary px-2 py-0.5 font-mono text-[11px] font-medium text-muted-foreground">
                {jobs?.length ?? 0}
              </span>
            </div>
            <Button variant="ghost" size="icon" className="size-7 text-muted-foreground" onClick={load} aria-label="Refresh">
              <RefreshCw className="size-3.5" />
            </Button>
          </div>

          <div className="flex items-center gap-1 border-b px-3 py-2">
            {(
              [
                ["all", "All"],
                ["review", reviewCount ? `Review (${reviewCount})` : "Review"],
                ["done", "Done"],
                ["failed", "Failed"],
              ] as [JobFilter, string][]
            ).map(([k, lbl]) => (
              <button
                key={k}
                type="button"
                onClick={() => setFilter(k)}
                className={cn(
                  "rounded-md px-2 py-1 text-xs font-medium transition-colors",
                  filter === k ? "bg-foreground text-background" : "text-muted-foreground hover:bg-secondary hover:text-foreground",
                )}
              >
                {lbl}
              </button>
            ))}
          </div>

          {err && <p className="border-b bg-destructive/10 px-4 py-2 text-xs text-destructive">{err}</p>}

          <ScrollArea className="min-h-0 flex-1">
            {jobs === null ? (
              <div className="flex items-center justify-center py-12 text-muted-foreground">
                <Loader2 className="size-4 animate-spin" />
              </div>
            ) : filtered.length === 0 ? (
              <div className="flex flex-col items-center gap-2.5 px-4 py-12 text-center">
                <span className="text-xs font-medium text-muted-foreground">{jobs.length === 0 ? "No jobs" : "No matching jobs"}</span>
              </div>
            ) : (
              <div className="divide-y">
                {filtered.map((s) => {
                  const selected = view.kind === "job" && view.id === s.job.id
                  return (
                    <button
                      key={s.job.id}
                      type="button"
                      onClick={() => navigate({ kind: "job", id: s.job.id })}
                      className={cn(
                        "group relative flex w-full items-start justify-between gap-3 px-4 py-3 text-left transition-colors",
                        selected ? "bg-background" : "hover:bg-background/70",
                      )}
                    >
                      {selected && <span className="absolute inset-y-0 left-0 w-0.5 bg-foreground" />}
                      <div className="min-w-0 flex-1">
                        <div className={cn("truncate text-sm", selected ? "font-semibold text-foreground" : "font-medium text-foreground")}>
                          {s.sources.join(", ") || "—"}
                        </div>
                        <div className="mt-1.5 flex flex-wrap items-center gap-2">
                          <StateBadge state={s.job.state} stage={s.job.stage} />
                          {s.job.state === "JOB_STATE_NEEDS_REVIEW" && (
                            <span className="text-[11px] font-medium text-amber-700">{s.open_items} open</span>
                          )}
                        </div>
                        {s.job.error && <p className="mt-1.5 line-clamp-2 text-xs text-destructive">{s.job.error}</p>}
                      </div>
                      <div className="flex shrink-0 flex-col items-end gap-1.5">
                        <span className="text-[11px] text-muted-foreground">{when(s.job.created_at)}</span>
                        <ChevronRight
                          className={cn(
                            "size-3.5 transition-transform",
                            selected ? "text-foreground" : "text-muted-foreground/40 group-hover:translate-x-0.5 group-hover:text-foreground",
                          )}
                        />
                      </div>
                    </button>
                  )
                })}
              </div>
            )}
          </ScrollArea>
          </div>
        </aside>

        {/* Right main pane: Welcome animation | New job form | Compare Diff | Selected job LiveView */}
        <main className="flex min-h-0 flex-1 flex-col overflow-hidden bg-background">
          {view.kind === "welcome" ? (
            <div className="min-h-0 flex-1 overflow-y-auto">
              <WelcomeStage onNewJob={() => navigate({ kind: "new" })} onRunDemo={() => runInstantDemo(QUICK_SAMPLES[0])} demoBusy={demoBusy} />
            </div>
          ) : view.kind === "new" ? (
            <div className="min-h-0 flex-1 overflow-y-auto">
              <div className="mx-auto w-full max-w-4xl px-6 py-6">
                <NewJobComposer
                  key={view.ontologyOverride ? "promoted" : "default"}
                  initialOntology={view.ontologyOverride}
                  onAuth={onAuth}
                  onInstantDemo={runInstantDemo}
                  demoBusy={demoBusy}
                  onCreated={async (jobId) => {
                    await load()
                    navigate({ kind: "job", id: jobId })
                  }}
                />
              </div>
            </div>
          ) : view.kind === "diff" ? (
            <DiffView jobs={jobs ?? []} initialBase={view.base} initialHead={view.head} onAuth={onAuth} />
          ) : (
            <JobDetailView
              id={view.id}
              onAuth={onAuth}
              onJobUpdated={load}
              onCompare={(jobId) => navigate({ kind: "diff", head: jobId })}
              onUseOntology={(nextOntology) => {
                localStorage.setItem("alchemy.ontology", nextOntology)
                navigate({ kind: "new", ontologyOverride: nextOntology })
              }}
            />
          )}
        </main>
      </div>
    </Shell>
  )
}

function NewJobComposer({
  initialOntology,
  onAuth,
  onInstantDemo,
  demoBusy,
  onCreated,
}: {
  initialOntology?: string
  onAuth: () => void
  onInstantDemo: (s: SampleSpec) => Promise<void>
  demoBusy: boolean
  onCreated: (jobId: string) => Promise<void>
}) {
  const [kind, setKind] = useState<SourceKind>(() => {
    if (initialOntology) return "SOURCE_KIND_DOCUMENT"
    const k = stored("kind", "SOURCE_KIND_DOCUMENT") as SourceKind
    return SOURCE_KINDS.some((x) => x.value === k) ? k : "SOURCE_KIND_DOCUMENT"
  })
  const [inputMode, setInputMode] = useState<"upload" | "paste">("upload")
  const [files, setFiles] = useState<File[]>([])
  const [pasteName, setPasteName] = useState("notes.md")
  const [pasteText, setPasteText] = useState("")

  const [endpoint, setEndpoint] = useState(stored("endpoint", "http://127.0.0.1:11434/v1"))
  const [model, setModel] = useState(stored("model", "qwen3.5:9b-mlx"))
  const [key, setKey] = useState("")

  const [showEmbedder, setShowEmbedder] = useState(false)
  const [embEndpoint, setEmbEndpoint] = useState(stored("emb_endpoint", ""))
  const [embModel, setEmbModel] = useState(stored("emb_model", ""))
  const [embKey, setEmbKey] = useState("")

  const [ontology, setOntology] = useState(() => initialOntology || stored("ontology", DEFAULT_ONTOLOGY))
  const [showOptOntology, setShowOptOntology] = useState(false)
  const [all, setAll] = useState(stored("all", "1") === "1")
  const [progress, setProgress] = useState<{ step: string; pct: number } | null>(null)
  const [over, setOver] = useState(false)
  const fileInput = useRef<HTMLInputElement>(null)

  const kindDef = SOURCE_KINDS.find((k) => k.value === kind) ?? SOURCE_KINDS[0]
  const doc = kind === "SOURCE_KIND_DOCUMENT"
  const needsLLM = kindDef.needsLLM
  const hasPayload = inputMode === "upload" ? files.length > 0 : pasteText.trim().length > 0

  const pickFiles = (fs: File[]) => {
    if (!fs.length) return
    setFiles(fs)
    setInputMode("upload")
    setKind(guessKind(fs[0].name))
  }

  const loadSample = (sample: SampleSpec) => {
    if (sample.instantRun) {
      void onInstantDemo(sample)
      return
    }
    setKind(sample.kind)
    setInputMode("paste")
    setPasteName(sample.filename)
    setPasteText(sample.content)
    if (sample.presetKey) {
      const preset = ONTOLOGY_PRESETS.find((p) => p.key === sample.presetKey)
      if (preset) {
        const targetPart = SOURCE_KINDS.find((k) => k.value === sample.kind)?.part || "prose"
        const vocab = Object.values(preset.doc.parts)[0]
        setOntology(JSON.stringify({ id: preset.doc.id, parts: { [targetPart]: vocab } }, null, 2))
      }
    }
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!hasPayload) return

    const useOntology = doc || (showOptOntology && ontology.trim().length > 0)
    if (useOntology && ontology.trim()) {
      try {
        JSON.parse(ontology)
      } catch (x) {
        toast.error(`Ontology: ${(x as Error).message}`)
        return
      }
    }

    const uploadFiles: File[] =
      inputMode === "upload"
        ? files
        : [new File([pasteText], pasteName.trim() || defaultFilename(kind), { type: "text/plain" })]

    for (const [k, v] of Object.entries({
      kind,
      endpoint,
      model,
      ontology,
      emb_endpoint: embEndpoint,
      emb_model: embModel,
      all: all ? "1" : "0",
    })) {
      localStorage.setItem(`alchemy.${k}`, v)
    }

    try {
      const ids: string[] = []
      for (const [i, f] of uploadFiles.entries()) {
        setProgress({ step: `Uploading ${f.name}`, pct: ((i + 0.5) / (uploadFiles.length + 1)) * 100 })
        ids.push((await api.upload(f, kind)).id)
      }
      setProgress({ step: "Starting job", pct: (uploadFiles.length / (uploadFiles.length + 1)) * 100 })

      const req: CreateJob = { source_ids: ids }
      if (kindDef.part) req.part = kindDef.part
      if (useOntology && ontology.trim()) req.ontology = ontology.trim()

      const models: NonNullable<CreateJob["models"]> = {}
      if (needsLLM && endpoint.trim() && model.trim()) {
        models.llm = {
          name: model.trim(),
          endpoint: endpoint.trim(),
          options: { temperature: "0", timeout: "300s" },
        }
        if (key) models.llm.api_key = key
      }
      if (showEmbedder && embEndpoint.trim() && embModel.trim()) {
        models.embedder = { name: embModel.trim(), endpoint: embEndpoint.trim() }
        if (embKey) models.embedder.api_key = embKey
      }
      if (models.llm || models.embedder) req.models = models
      if (doc && all) req.review = { enabled: true, all_inferred: true }

      const job = await api.create(req)
      setFiles([])
      setKey("")
      setProgress(null)
      await onCreated(job.id)
    } catch (x) {
      if (x instanceof Unauthorized) return onAuth()
      toast.error((x as Error).message)
      setProgress(null)
    }
  }

  return (
    <form className="grid gap-5" onSubmit={submit}>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">New job</h1>
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="mr-1 text-xs font-medium text-muted-foreground">Try:</span>
          {QUICK_SAMPLES.map((s) => (
            <Button
              key={s.id}
              type="button"
              variant={s.instantRun ? "default" : "outline"}
              size="sm"
              disabled={demoBusy || !!progress}
              onClick={() => loadSample(s)}
              className={cn("h-7 gap-1.5 px-2.5 text-xs", s.instantRun && "bg-foreground text-background hover:bg-foreground/90")}
            >
              {s.instantRun ? <Sparkles className="size-3" /> : <FileCode2 className="size-3" />}
              {s.instantRun ? `Run ${s.label}` : s.label}
            </Button>
          ))}
        </div>
      </div>

      {/* 1. Source kind cards */}
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        {SOURCE_KINDS.map((k) => {
          const Icon = KIND_ICON[k.value]
          const active = kind === k.value
          return (
            <button
              key={k.value}
              type="button"
              onClick={() => {
                setKind(k.value)
                if (inputMode === "paste" && !pasteText.trim()) setPasteName(defaultFilename(k.value))
              }}
              className={cn(
                "flex flex-col items-start gap-2 rounded-lg border p-3 text-left transition-all",
                active
                  ? "border-foreground bg-foreground/[0.03] ring-1 ring-foreground"
                  : "border-border bg-card hover:border-foreground/30 hover:bg-muted/30",
              )}
            >
              <div className="flex w-full items-center justify-between">
                <Icon className={cn("size-4", active ? "text-foreground" : "text-muted-foreground")} />
                <span
                  className={cn(
                    "rounded px-1.5 py-0.5 text-[10px] font-medium",
                    k.needsLLM ? "bg-amber-50 text-amber-800" : "bg-emerald-50 text-emerald-700",
                  )}
                >
                  {k.needsLLM ? "LLM" : "No LLM"}
                </span>
              </div>
              <div>
                <div className="text-sm font-medium text-foreground">{k.label}</div>
                <div className="mt-0.5 font-mono text-[11px] text-muted-foreground">{k.exts}</div>
              </div>
            </button>
          )
        })}
      </div>

      {/* 2. Source input */}
      <div className="rounded-lg border bg-card">
        <div className="flex items-center justify-between border-b px-3.5 py-2">
          <div className="inline-flex rounded-md border bg-muted/50 p-0.5">
            <button
              type="button"
              onClick={() => setInputMode("upload")}
              className={cn(
                "inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs font-medium transition-colors",
                inputMode === "upload" ? "bg-background text-foreground shadow-2xs" : "text-muted-foreground hover:text-foreground",
              )}
            >
              <Upload className="size-3.5" />
              Upload files
            </button>
            <button
              type="button"
              onClick={() => setInputMode("paste")}
              className={cn(
                "inline-flex items-center gap-1.5 rounded px-2.5 py-1 text-xs font-medium transition-colors",
                inputMode === "paste" ? "bg-background text-foreground shadow-2xs" : "text-muted-foreground hover:text-foreground",
              )}
            >
              <FileCode2 className="size-3.5" />
              Paste text
            </button>
          </div>
          {inputMode === "upload" && files.length > 0 && (
            <button type="button" onClick={() => setFiles([])} className="text-xs text-muted-foreground hover:text-foreground">
              Clear ({files.length})
            </button>
          )}
        </div>

        <div className="p-3.5">
          {inputMode === "upload" ? (
            <div
              role="button"
              tabIndex={0}
              onClick={() => fileInput.current?.click()}
              onKeyDown={(e) => e.key === "Enter" && fileInput.current?.click()}
              onDragOver={(e) => {
                e.preventDefault()
                setOver(true)
              }}
              onDragLeave={() => setOver(false)}
              onDrop={(e) => {
                e.preventDefault()
                setOver(false)
                pickFiles([...e.dataTransfer.files])
              }}
              className={cn(
                "flex cursor-pointer flex-col items-center justify-center gap-2 rounded-md border border-dashed px-4 py-7 text-center transition-colors hover:border-foreground/40 hover:bg-muted/30",
                over && "border-foreground bg-muted/50",
              )}
            >
              <FileUp className="size-5 text-muted-foreground" />
              {files.length ? (
                <div className="flex flex-wrap justify-center gap-1.5">
                  {files.map((f) => (
                    <span key={f.name} className="inline-flex items-center gap-1.5 rounded-md border bg-background px-2.5 py-1 text-xs font-medium">
                      <span>{f.name}</span>
                      <span className="font-mono text-[10px] text-muted-foreground">{fmtSize(f.size)}</span>
                      <X
                        className="size-3 cursor-pointer text-muted-foreground hover:text-foreground"
                        onClick={(e) => {
                          e.stopPropagation()
                          setFiles(files.filter((g) => g !== f))
                        }}
                      />
                    </span>
                  ))}
                </div>
              ) : (
                <div className="text-xs text-muted-foreground">
                  Drop <span className="font-mono text-foreground">{kindDef.exts}</span> or click to browse
                </div>
              )}
              <input ref={fileInput} type="file" multiple hidden onChange={(e) => pickFiles([...(e.target.files ?? [])])} />
            </div>
          ) : (
            <div className="grid gap-2.5">
              <div className="flex items-center gap-2.5">
                <Label htmlFor="paste-name" className="w-16 shrink-0 text-xs text-muted-foreground">
                  Filename
                </Label>
                <Input
                  id="paste-name"
                  value={pasteName}
                  onChange={(e) => setPasteName(e.target.value)}
                  placeholder={defaultFilename(kind)}
                  className="h-8 max-w-xs font-mono text-xs"
                />
              </div>
              <Textarea
                spellCheck={false}
                value={pasteText}
                onChange={(e) => setPasteText(e.target.value)}
                placeholder={pastePlaceholder(kind)}
                className="h-44 font-mono text-xs leading-relaxed"
              />
            </div>
          )}
        </div>
      </div>

      {/* 3. Model settings */}
      {needsLLM && (
        <div className="rounded-lg border bg-card">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b px-3.5 py-2.5">
            <Label className="text-xs font-semibold tracking-wide uppercase">Model</Label>
            <div className="flex items-center gap-1">
              {MODEL_PRESETS.map((p) => (
                <button
                  key={p.label}
                  type="button"
                  onClick={() => {
                    setEndpoint(p.endpoint)
                    setModel(p.model)
                  }}
                  className={cn(
                    "rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors",
                    endpoint === p.endpoint
                      ? "border-foreground/20 bg-foreground text-background"
                      : "border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
                  )}
                >
                  {p.label}
                </button>
              ))}
            </div>
          </div>

          <div className="grid gap-3 p-3.5 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,0.9fr)]">
            <div className="grid gap-1.5">
              <Label htmlFor="endpoint" className="text-xs text-muted-foreground">
                Endpoint
              </Label>
              <Input id="endpoint" value={endpoint} onChange={(e) => setEndpoint(e.target.value)} className="h-8 font-mono text-xs" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="model" className="text-xs text-muted-foreground">
                Model
              </Label>
              <Input id="model" value={model} onChange={(e) => setModel(e.target.value)} className="h-8 font-mono text-xs" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="key" className="text-xs text-muted-foreground">
                API key
              </Label>
              <Input id="key" type="password" autoComplete="off" value={key} onChange={(e) => setKey(e.target.value)} placeholder="optional" className="h-8 text-xs" />
            </div>
          </div>

          <div className="border-t px-3.5 py-2">
            <button
              type="button"
              onClick={() => setShowEmbedder((v) => !v)}
              className="inline-flex items-center gap-1.5 text-xs font-medium text-muted-foreground hover:text-foreground"
            >
              <ChevronDown className={cn("size-3.5 transition-transform", !showEmbedder && "-rotate-90")} />
              Embedder (optional)
            </button>
            {showEmbedder && (
              <div className="mt-2.5 grid gap-3 pb-1.5 sm:grid-cols-[minmax(0,1.4fr)_minmax(0,1fr)_minmax(0,0.9fr)]">
                <div className="grid gap-1.5">
                  <Label htmlFor="emb-endpoint" className="text-xs text-muted-foreground">
                    Endpoint
                  </Label>
                  <Input
                    id="emb-endpoint"
                    value={embEndpoint}
                    onChange={(e) => setEmbEndpoint(e.target.value)}
                    placeholder="http://127.0.0.1:11434/v1"
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="emb-model" className="text-xs text-muted-foreground">
                    Model
                  </Label>
                  <Input
                    id="emb-model"
                    value={embModel}
                    onChange={(e) => setEmbModel(e.target.value)}
                    placeholder="nomic-embed-text"
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="emb-key" className="text-xs text-muted-foreground">
                    API key
                  </Label>
                  <Input
                    id="emb-key"
                    type="password"
                    autoComplete="off"
                    value={embKey}
                    onChange={(e) => setEmbKey(e.target.value)}
                    placeholder="optional"
                    className="h-8 text-xs"
                  />
                </div>
              </div>
            )}
          </div>
        </div>
      )}

      {/* 4. Ontology editor */}
      {doc ? (
        <OntologyEditor value={ontology} part={kindDef.part} onChange={setOntology} />
      ) : (
        <div className="rounded-lg border bg-card">
          <button
            type="button"
            onClick={() => setShowOptOntology((v) => !v)}
            className="flex w-full items-center justify-between px-3.5 py-2.5 text-left text-xs font-medium text-muted-foreground hover:text-foreground"
          >
            <span className="inline-flex items-center gap-1.5">
              <ChevronDown className={cn("size-3.5 transition-transform", !showOptOntology && "-rotate-90")} />
              Ontology (optional)
            </span>
          </button>
          {showOptOntology && (
            <div className="border-t p-3">
              <OntologyEditor value={ontology} part={kindDef.part} onChange={setOntology} />
            </div>
          )}
        </div>
      )}

      {progress && (
        <div className="grid gap-1.5">
          <Progress value={progress.pct} className="h-1.5" />
          <span className="text-xs text-muted-foreground">{progress.step}…</span>
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3 border-t pt-4">
        <div>
          {doc && (
            <Label className="flex cursor-pointer items-center gap-2 text-sm font-normal">
              <Checkbox checked={all} onCheckedChange={(v) => setAll(v === true)} />
              <span className="text-xs font-medium">Review every record</span>
            </Label>
          )}
        </div>

        <Button type="submit" size="default" disabled={!hasPayload || !!progress} className="h-9 gap-2 px-5 font-medium">
          {progress ? <Loader2 className="size-4 animate-spin" /> : <Play className="size-3.5" />}
          Run job
        </Button>
      </div>
    </form>
  )
}

function defaultFilename(kind: SourceKind): string {
  switch (kind) {
    case "SOURCE_KIND_DDL":
      return "schema.sql"
    case "SOURCE_KIND_TABULAR":
      return "data.csv"
    case "SOURCE_KIND_GRAPH":
      return "graph.json"
    default:
      return "document.md"
  }
}

function pastePlaceholder(kind: SourceKind): string {
  switch (kind) {
    case "SOURCE_KIND_DDL":
      return "CREATE TABLE users (id BIGINT PRIMARY KEY, org_id BIGINT REFERENCES orgs(id));"
    case "SOURCE_KIND_TABULAR":
      return "id,name,owner_id\nsvc-1,Gateway,u-1"
    case "SOURCE_KIND_GRAPH":
      return '{"entities": [], "relations": []}'
    default:
      return "# Title\n\nAlice leads Ravel at Northstar Labs."
  }
}
