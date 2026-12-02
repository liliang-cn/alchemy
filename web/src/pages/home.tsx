import { FileUp, Loader2, Play, RefreshCw, X } from "lucide-react"
import { useCallback, useEffect, useRef, useState } from "react"
import { toast } from "sonner"

import { Shell } from "@/components/shell"
import { StateBadge } from "@/components/state-badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Progress } from "@/components/ui/progress"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { api, Unauthorized, type CreateJob, type JobSummary } from "@/lib/api"
import { cn } from "@/lib/utils"

const KINDS = [
  { value: "SOURCE_KIND_DOCUMENT", label: "Document", part: "prose", hint: ".md .txt .html .pdf" },
  { value: "SOURCE_KIND_DDL", label: "SQL schema", part: "schema", hint: ".sql" },
  { value: "SOURCE_KIND_TABULAR", label: "Table", part: "tabular", hint: ".csv" },
  { value: "SOURCE_KIND_GRAPH", label: "Graph", part: "", hint: "" },
] as const

const EXAMPLE = JSON.stringify(
  {
    id: "my-ontology@1",
    parts: {
      prose: {
        entities: [{ name: "Person" }, { name: "Organization" }, { name: "Project" }],
        relations: [
          { name: "WORKS_AT", from: ["Person"], to: ["Organization"] },
          { name: "WORKS_ON", from: ["Person"], to: ["Project"] },
          { name: "DEPENDS_ON", from: ["Project"], to: ["Project"] },
        ],
      },
    },
  },
  null,
  2,
)

function guessKind(name: string) {
  const n = name.toLowerCase()
  if (n.endsWith(".sql")) return "SOURCE_KIND_DDL"
  if (n.endsWith(".csv") || n.endsWith(".tsv")) return "SOURCE_KIND_TABULAR"
  return "SOURCE_KIND_DOCUMENT"
}

const when = (iso?: string) => {
  if (!iso) return ""
  const d = new Date(iso)
  const mins = Math.round((Date.now() - d.getTime()) / 60000)
  if (mins < 1) return "just now"
  if (mins < 60) return `${mins} min ago`
  return d.toLocaleString()
}

const stored = (k: string, d: string) => localStorage.getItem(`alchemy.${k}`) ?? d

export function Home({ onAuth }: { onAuth: () => void }) {
  const [jobs, setJobs] = useState<JobSummary[] | null>(null)
  const [err, setErr] = useState("")
  const timer = useRef<number>(0)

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

  return (
    <Shell>
      <main className="mx-auto grid w-full max-w-7xl flex-1 items-start gap-6 p-6 lg:grid-cols-[minmax(0,1fr)_400px]">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between">
            <CardTitle>Jobs</CardTitle>
            <Button variant="ghost" size="icon" onClick={load} aria-label="Refresh">
              <RefreshCw />
            </Button>
          </CardHeader>
          <CardContent>
            {err && <p className="mb-3 text-sm text-destructive">{err}</p>}
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Files</TableHead>
                  <TableHead>State</TableHead>
                  <TableHead>Review</TableHead>
                  <TableHead className="text-right">Created</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {jobs === null && (
                  <TableRow>
                    <TableCell colSpan={4} className="py-10 text-center text-muted-foreground">
                      <Loader2 className="mx-auto size-4 animate-spin" />
                    </TableCell>
                  </TableRow>
                )}
                {jobs?.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={4} className="py-10 text-center text-muted-foreground">
                      No jobs
                    </TableCell>
                  </TableRow>
                )}
                {jobs?.map((s) => (
                  <TableRow key={s.job.id} className="cursor-pointer" onClick={() => (location.href = `/ui/jobs/${encodeURIComponent(s.job.id)}`)}>
                    <TableCell className="max-w-80">
                      <div className="truncate font-medium">{s.sources.join(", ") || "—"}</div>
                      <div className="font-mono text-[11px] text-muted-foreground">{s.job.id.slice(0, 12)}</div>
                      {s.job.error && <div className="mt-1 line-clamp-2 text-xs whitespace-normal text-destructive">{s.job.error}</div>}
                    </TableCell>
                    <TableCell>
                      <StateBadge state={s.job.state} stage={s.job.stage} />
                    </TableCell>
                    <TableCell>
                      {s.job.state === "JOB_STATE_NEEDS_REVIEW" && (
                        <span className="text-sm font-medium text-amber-700">{s.open_items} open</span>
                      )}
                    </TableCell>
                    <TableCell className="text-right text-sm text-muted-foreground">{when(s.job.created_at)}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </CardContent>
        </Card>
        <NewJob onStarted={load} onAuth={onAuth} />
      </main>
    </Shell>
  )
}

function NewJob({ onStarted, onAuth }: { onStarted: () => void; onAuth: () => void }) {
  const [files, setFiles] = useState<File[]>([])
  const [kind, setKind] = useState(stored("kind", "SOURCE_KIND_DOCUMENT"))
  const [endpoint, setEndpoint] = useState(stored("endpoint", "http://127.0.0.1:11434/v1"))
  const [model, setModel] = useState(stored("model", "qwen3.5:9b-mlx"))
  const [key, setKey] = useState("")
  const [ontology, setOntology] = useState(stored("ontology", EXAMPLE))
  const [all, setAll] = useState(stored("all", "1") === "1")
  const [progress, setProgress] = useState<{ step: string; pct: number } | null>(null)
  const [over, setOver] = useState(false)
  const input = useRef<HTMLInputElement>(null)

  const doc = kind === "SOURCE_KIND_DOCUMENT"
  const part = KINDS.find((k) => k.value === kind)?.part ?? ""

  const pick = (fs: File[]) => {
    if (!fs.length) return
    setFiles(fs)
    setKind(guessKind(fs[0].name))
  }

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!files.length) return
    if (ontology.trim()) {
      try {
        JSON.parse(ontology)
      } catch (x) {
        toast.error(`Ontology: ${(x as Error).message}`)
        return
      }
    }
    for (const [k, v] of Object.entries({ kind, endpoint, model, ontology, all: all ? "1" : "0" })) localStorage.setItem(`alchemy.${k}`, v)
    try {
      const ids: string[] = []
      for (const [i, f] of files.entries()) {
        setProgress({ step: `Uploading ${f.name}`, pct: (i / (files.length + 1)) * 100 })
        ids.push((await api.upload(f, kind)).id)
      }
      setProgress({ step: "Starting", pct: (files.length / (files.length + 1)) * 100 })
      const req: CreateJob = { source_ids: ids }
      if (part) req.part = part
      if (ontology.trim()) req.ontology = ontology.trim()
      if (doc) {
        req.models = { llm: { name: model.trim(), endpoint: endpoint.trim(), options: { temperature: "0", timeout: "300s" } } }
        if (key) req.models.llm!.api_key = key
        if (all) req.review = { enabled: true, all_inferred: true }
      }
      const job = await api.create(req)
      toast.success("Job started", {
        action: { label: "Open", onClick: () => (location.href = `/ui/jobs/${encodeURIComponent(job.id)}`) },
      })
      setFiles([])
      setKey("")
      onStarted()
    } catch (x) {
      if (x instanceof Unauthorized) return onAuth()
      toast.error((x as Error).message)
    } finally {
      setProgress(null)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>New job</CardTitle>
      </CardHeader>
      <CardContent>
        <form className="grid gap-4" onSubmit={submit}>
          <div
            role="button"
            tabIndex={0}
            onClick={() => input.current?.click()}
            onKeyDown={(e) => e.key === "Enter" && input.current?.click()}
            onDragOver={(e) => {
              e.preventDefault()
              setOver(true)
            }}
            onDragLeave={() => setOver(false)}
            onDrop={(e) => {
              e.preventDefault()
              setOver(false)
              pick([...e.dataTransfer.files])
            }}
            className={cn(
              "flex cursor-pointer flex-col items-center gap-2 rounded-lg border-2 border-dashed px-4 py-6 text-center text-sm transition-colors hover:border-primary/50 hover:bg-muted/40",
              over && "border-primary bg-primary/5",
            )}
          >
            <FileUp className="size-6 text-muted-foreground" />
            {files.length ? (
              <div className="flex flex-wrap justify-center gap-1.5">
                {files.map((f) => (
                  <span key={f.name} className="inline-flex items-center gap-1 rounded-md bg-secondary px-2 py-0.5 text-xs font-medium">
                    {f.name}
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
              <span className="text-muted-foreground">Drop files or click to choose</span>
            )}
            <input ref={input} type="file" multiple hidden onChange={(e) => pick([...(e.target.files ?? [])])} />
          </div>

          <div className="grid gap-2">
            <Label>Kind</Label>
            <Select value={kind} onValueChange={setKind}>
              <SelectTrigger className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {KINDS.map((k) => (
                  <SelectItem key={k.value} value={k.value}>
                    {k.label}
                    {k.hint && <span className="text-muted-foreground">{k.hint}</span>}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>

          {doc && (
            <div className="grid gap-3 rounded-lg border bg-muted/30 p-3">
              <div className="grid gap-2">
                <Label htmlFor="endpoint">Model endpoint</Label>
                <Input id="endpoint" value={endpoint} onChange={(e) => setEndpoint(e.target.value)} />
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div className="grid gap-2">
                  <Label htmlFor="model">Model</Label>
                  <Input id="model" value={model} onChange={(e) => setModel(e.target.value)} />
                </div>
                <div className="grid gap-2">
                  <Label htmlFor="key">API key</Label>
                  <Input id="key" type="password" autoComplete="off" value={key} onChange={(e) => setKey(e.target.value)} />
                </div>
              </div>
            </div>
          )}

          <div className="grid gap-2">
            <div className="flex items-center justify-between">
              <Label htmlFor="ontology">Ontology</Label>
              <Button type="button" variant="link" size="sm" className="h-auto p-0 text-xs" onClick={() => setOntology(EXAMPLE)}>
                Example
              </Button>
            </div>
            <Textarea id="ontology" spellCheck={false} value={ontology} onChange={(e) => setOntology(e.target.value)} className="h-56 font-mono text-xs" />
          </div>

          {doc && (
            <Label className="flex cursor-pointer items-center gap-2.5 rounded-lg border p-3 font-normal has-[[data-state=checked]]:border-primary/40 has-[[data-state=checked]]:bg-primary/5">
              <Checkbox checked={all} onCheckedChange={(v) => setAll(v === true)} />
              <span className="font-medium">Review every record</span>
            </Label>
          )}

          {progress && (
            <div className="grid gap-1.5">
              <Progress value={progress.pct} />
              <span className="text-xs text-muted-foreground">{progress.step}…</span>
            </div>
          )}

          <Button type="submit" size="lg" disabled={!files.length || !!progress}>
            {progress ? <Loader2 className="animate-spin" /> : <Play />}
            Upload and run
          </Button>
        </form>
      </CardContent>
    </Card>
  )
}
