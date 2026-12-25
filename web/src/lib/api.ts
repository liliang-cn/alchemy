// The /ui/ routes, typed. Field names are the proto's (the gateway marshals
// with UseProtoNames), enums arrive as their full names.

export type JobState =
  | "JOB_STATE_UNSPECIFIED"
  | "JOB_STATE_PENDING"
  | "JOB_STATE_RUNNING"
  | "JOB_STATE_NEEDS_REVIEW"
  | "JOB_STATE_SUCCEEDED"
  | "JOB_STATE_FAILED"
  | "JOB_STATE_EXPIRED"
  | "JOB_STATE_CANCELLED"

export type Producer =
  | "PRODUCER_UNSPECIFIED"
  | "PRODUCER_DDL"
  | "PRODUCER_GRAPH_IMPORT"
  | "PRODUCER_TABULAR"
  | "PRODUCER_LLM_EXTRACT"
  | "PRODUCER_HUMAN"

export type ReviewKind =
  | "REVIEW_KIND_UNSPECIFIED"
  | "REVIEW_KIND_CONFLICT"
  | "REVIEW_KIND_VIOLATION"
  | "REVIEW_KIND_GUESS"
  | "REVIEW_KIND_LOW_CONFIDENCE"
  | "REVIEW_KIND_DUPLICATE"
  | "REVIEW_KIND_UNCHECKED"

export type ReviewVerb =
  | "REVIEW_VERB_ACCEPT"
  | "REVIEW_VERB_REJECT"
  | "REVIEW_VERB_EDIT"
  | "REVIEW_VERB_ALWAYS"

export type RefKind = "REF_KIND_UNSPECIFIED" | "REF_KIND_ENTITY" | "REF_KIND_RELATION" | "REF_KIND_CHUNK"

export type ViolationKind =
  | "VIOLATION_KIND_UNSPECIFIED"
  | "VIOLATION_KIND_UNKNOWN_ENTITY_TYPE"
  | "VIOLATION_KIND_UNKNOWN_RELATION_TYPE"
  | "VIOLATION_KIND_RELATION_NOT_ALLOWED"
  | "VIOLATION_KIND_DANGLING_RELATION"
  | "VIOLATION_KIND_MALFORMED_ROW"
  | "VIOLATION_KIND_UNNAMED_COLUMN"
  | "VIOLATION_KIND_MISSING_ID"
  | "VIOLATION_KIND_DUPLICATE_ID"
  | "VIOLATION_KIND_UNKNOWN_ATTRIBUTE"
  | "VIOLATION_KIND_UNVERIFIED_QUOTE"

export interface Job {
  id: string
  state: JobState
  created_at?: string
  expires_at?: string
  stage?: string
  error?: string
}

export interface JobSummary {
  job: Job
  sources: string[]
  open_items: number
}

export interface Provenance {
  source: string
  chunk: number
  producer: Producer
  model: string
  ontology: string
  chunking: string
  confidence: number
  reviewed_by: string
  rule_set: string
  ruled_by: string
  by: string
  at: string
  quote?: string
}

export interface Entity {
  id: string
  type: string
  name: string
  attributes?: Record<string, unknown> | null
  provenance?: Provenance
  aliases?: string[]
}

export interface Relation {
  from: string
  to: string
  type: string
  attributes?: Record<string, unknown> | null
  provenance?: Provenance
  key?: string
  valid_from?: string
  valid_to?: string
}

export interface Chunk {
  index: number
  text: string
  source: string
  heading?: string
  locator?: string
}

export interface Ref {
  kind: RefKind
  id: string
  from: string
  to: string
  type: string
  key: string
  provenance?: Provenance
}

export interface Claim {
  statement: string
  provenance?: Provenance
  about?: Ref
}

export interface Conflict {
  kind: string
  subject: string
  detail: string
  left?: Claim
  right?: Claim
}

export interface Violation {
  kind: ViolationKind | string
  detail: string
  subject: string
  provenance?: Provenance
}

export interface Counts {
  entities: number
  relations: number
  deterministic: number
  inferred: number
  violations: number
  conflicts: number
  guesses: number
  chunks_empty: number
  chunks_unread: number
  dropped: number
  duplicates: number
  chunks: number
  vectors: number
}

export interface Proposal {
  kind: string
  type: string
  from?: string[]
  to?: string[]
  records: number
}

export interface Result {
  entities: Entity[]
  relations: Relation[]
  chunks: Chunk[]
  conflicts: Conflict[]
  violations: Violation[]
  guesses: unknown[]
  duplicates: unknown[]
  counts?: Counts
  supersessions?: unknown[]
  proposals?: Proposal[]
}

export interface DiffFieldChange {
  field: string
  before?: unknown
  after?: unknown
}

export interface DiffEntityChange {
  id: string
  type: string
  name: string
  fields?: string[]
  changes: DiffFieldChange[]
}

export interface DiffJobsResponse {
  base_job_id?: string
  head_job_id?: string
  summary?: {
    added_entities?: number
    removed_entities?: number
    changed_entities?: number
    added_relations?: number
    removed_relations?: number
  }
  added_entities?: Entity[]
  removed_entities?: Entity[]
  changed_entities?: DiffEntityChange[]
  added_relations?: Relation[]
  removed_relations?: Relation[]
}

export interface GraphDiff {
  base_job: string
  head_job: string
  summary: {
    added_entities: number
    removed_entities: number
    changed_entities: number
    added_relations: number
    removed_relations: number
  }
  names: Record<string, string>
  added_entities: Entity[]
  removed_entities: Entity[]
  changed_entities: DiffEntityChange[]
  added_relations: Relation[]
  removed_relations: Relation[]
}

export interface ExtendOntologyResult {
  id: string
  added: string[]
  ontology: string
}

export interface Graph {
  job: Job
  held: boolean
  because?: string
  truncated: boolean
  result: Result
}

export interface ReviewAnswer {
  verb: ReviewVerb
  by: string
  note: string
  at?: string
}

export interface ReviewItem {
  job_id: string
  id: string
  kind: ReviewKind
  rank: number
  subject: string
  summary: string
  shape: string
  targets: Ref[]
  provenance?: Provenance
  answer?: ReviewAnswer | null
  passage?: string
}

export interface Findings {
  job_id: string
  state: JobState
  items: ReviewItem[]
  holding: number
}

export interface Edit {
  type?: string
  name?: string
  from?: string
  to?: string
  into?: string
}

export interface Decision {
  item_id: string
  verb: ReviewVerb
  by: string
  note: string
  edit?: Edit
}

export interface DecideResponse {
  job_id: string
  state: JobState
  applied: number
  remaining_holding: number
  rejected: { item_id: string; reason: string }[]
}

export interface ModelSpec {
  name: string
  endpoint: string
  api_key?: string
  options?: Record<string, string>
}

export interface ModelCall {
  model: string
  stage: string
  calls: number
  tokens?: number
}

export interface JobEvent {
  at?: string
  state?: JobState
  stage?: string
  counts?: Counts
  conflict?: Conflict
  model_calls?: number | string
  model_calls_by_stage?: ModelCall[]
  message?: string
}

export interface KnownEntity {
  id?: string
  type: string
  name: string
  aliases?: string[]
}

export interface TabularOptions {
  sheet?: string
  header_row?: number
  auto_header?: boolean
  fill_merged?: boolean
}

export interface CreateJobRequest {
  source_ids: string[]
  part?: string
  ontology?: string
  models?: { llm?: ModelSpec; embedder?: ModelSpec }
  review?: { enabled: boolean; all_inferred?: boolean }
  known_entities?: KnownEntity[]
  base_job_id?: string
  reuse_across_ontology?: boolean
  ocr_mixed_media?: boolean
  tabular?: TabularOptions
}

export type CreateJob = CreateJobRequest

export class Unauthorized extends Error {}

export class HttpError extends Error {
  status: number
  constructor(status: number, message: string) {
    super(message)
    this.status = status
  }
}

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  const r = await fetch(url, {
    credentials: "same-origin",
    ...init,
    headers: { Accept: "application/json", ...(init?.headers ?? {}) },
  })
  if (r.status === 401) throw new Unauthorized("sign in")
  if (!r.ok) throw new HttpError(r.status, (await r.text()).trim() || r.statusText)
  return (await r.json()) as T
}

const json = (body: unknown): RequestInit => ({
  method: "POST",
  body: JSON.stringify(body),
  headers: { "Content-Type": "application/json" },
})

export const api = {
  signIn: async (token: string) => {
    const r = await fetch("/ui/session", {
      method: "POST",
      credentials: "same-origin",
      headers: { Authorization: `Bearer ${token}` },
    })
    if (!r.ok) throw new Error(r.status === 401 ? "That token was not accepted." : (await r.text()) || r.statusText)
  },
  signOut: () => fetch("/ui/session", { method: "DELETE", credentials: "same-origin" }),
  jobs: () => call<{ jobs: JobSummary[] }>("/ui/jobs").then((d) => d.jobs ?? []),
  upload: (file: File, kind: string) => {
    const q = new URLSearchParams({ name: file.name, kind, media_type: mediaType(file) })
    return call<{ id: string }>(`/ui/sources?${q}`, {
      method: "POST",
      body: file,
      headers: { "Content-Type": "application/octet-stream" },
    })
  },
  create: (req: CreateJob) => call<Job>("/ui/jobs", json(req)),
  graph: (id: string) => call<Graph>(`/ui/jobs/${encodeURIComponent(id)}/graph`),
  watchEvents: (id: string, onEvent: (ev: JobEvent) => void, onDone?: () => void) => {
    const es = new EventSource(`/ui/jobs/${encodeURIComponent(id)}/events`, { withCredentials: true })
    es.onmessage = (msg) => {
      try {
        onEvent(JSON.parse(msg.data) as JobEvent)
      } catch {
        // Ignore malformed frames
      }
    }
    es.addEventListener("done", () => {
      es.close()
      onDone?.()
    })
    es.onerror = () => {
      if (es.readyState === EventSource.CLOSED) onDone?.()
    }
    return () => es.close()
  },
  findings: (id: string) => call<Findings>(`/ui/jobs/${encodeURIComponent(id)}/findings`),
  decide: (id: string, decisions: Decision[]) =>
    call<DecideResponse>(`/ui/jobs/${encodeURIComponent(id)}/decisions`, json({ decisions })),
  diff: (base: string, head: string) => {
    const q = new URLSearchParams({ base, head })
    return call<GraphDiff>(`/ui/diff?${q}`)
  },
  diffJobs: (baseJobId: string, headJobId: string) =>
    call<DiffJobsResponse>(`/v1/jobs/${encodeURIComponent(baseJobId)}/diff/${encodeURIComponent(headJobId)}`),
  extendOntology: (body: { ontology: string; part: string; by: string; new_id?: string; proposals: Proposal[] }) =>
    call<ExtendOntologyResult>("/ui/ontology/extend", json(body)),
  assert: (body: {
    entities?: Entity[]
    relations?: Relation[]
    by: string
    note: string
    supersedes?: { retires: string; reason: string }[]
  }) => call<Result>("/ui/assertions", json(body)),
}

function mediaType(f: File): string {
  if (f.type) return f.type
  const n = f.name.toLowerCase()
  if (n.endsWith(".md")) return "text/markdown"
  if (n.endsWith(".sql")) return "application/sql"
  if (n.endsWith(".csv")) return "text/csv"
  if (n.endsWith(".tsv")) return "text/tab-separated-values"
  if (n.endsWith(".xlsx")) return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
  if (n.endsWith(".docx")) return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
  if (n.endsWith(".pptx")) return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
  if (n.endsWith(".pdf")) return "application/pdf"
  if (n.endsWith(".png")) return "image/png"
  if (n.endsWith(".jpg") || n.endsWith(".jpeg")) return "image/jpeg"
  if (n.endsWith(".webp")) return "image/webp"
  if (n.endsWith(".html") || n.endsWith(".htm")) return "text/html"
  if (n.endsWith(".json")) return "application/json"
  return "text/plain"
}


export function label(s: string): string {
  return s
    .replace(/^(JOB_STATE|REVIEW_KIND|REVIEW_VERB|PRODUCER|VIOLATION_KIND|CONFLICT_KIND|DUPLICATE_SIGNAL)_/, "")
    .replace(/_/g, " ")
    .toLowerCase()
}

export const deterministic = (p?: Producer) =>
  p === "PRODUCER_DDL" || p === "PRODUCER_GRAPH_IMPORT" || p === "PRODUCER_TABULAR" || p === "PRODUCER_HUMAN"
