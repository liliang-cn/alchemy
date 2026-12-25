export type SourceKind = "SOURCE_KIND_DOCUMENT" | "SOURCE_KIND_DDL" | "SOURCE_KIND_TABULAR" | "SOURCE_KIND_GRAPH"

export interface KindDef {
  value: SourceKind
  label: string
  part: "prose" | "schema" | "tabular" | ""
  exts: string
  needsLLM: boolean
}

export const SOURCE_KINDS: KindDef[] = [
  { value: "SOURCE_KIND_DDL", label: "SQL schema", part: "schema", exts: ".sql", needsLLM: false },
  { value: "SOURCE_KIND_DOCUMENT", label: "Document", part: "prose", exts: ".md .txt .html .pdf .docx .pptx .png .jpg .webp", needsLLM: true },
  { value: "SOURCE_KIND_TABULAR", label: "Table", part: "tabular", exts: ".csv .tsv .xlsx", needsLLM: true },
  { value: "SOURCE_KIND_GRAPH", label: "Graph", part: "", exts: ".json", needsLLM: false },
]

export const UPLOAD_ACCEPT = ".sql,.md,.txt,.html,.htm,.pdf,.docx,.pptx,.png,.jpg,.jpeg,.webp,.csv,.tsv,.xlsx,.json"

export function guessKind(name: string): SourceKind {
  const n = name.toLowerCase()
  if (n.endsWith(".sql")) return "SOURCE_KIND_DDL"
  if (n.endsWith(".csv") || n.endsWith(".tsv") || n.endsWith(".xlsx")) return "SOURCE_KIND_TABULAR"
  if (n.endsWith(".json")) return "SOURCE_KIND_GRAPH"
  if (n.endsWith(".pptx") || n.endsWith(".png") || n.endsWith(".jpg") || n.endsWith(".jpeg") || n.endsWith(".webp")) {
    return "SOURCE_KIND_DOCUMENT"
  }
  return "SOURCE_KIND_DOCUMENT"
}

export interface OntologyEntity {
  name: string
  supers?: string[]
  description?: string
  attributes?: string[]
  examples?: string[]
}

export interface OntologyRelation {
  name: string
  description?: string
  examples?: string[]
  from?: string[]
  to?: string[]
  both_ways?: boolean
  at_most_one_in?: boolean
  at_most_one_out?: boolean
}

export interface OntologyVocabulary {
  entities: OntologyEntity[]
  relations: OntologyRelation[]
}

export interface OntologyDoc {
  id: string
  parts: Record<string, OntologyVocabulary>
}

export interface OntologyPreset {
  key: string
  label: string
  doc: OntologyDoc
}

export const ONTOLOGY_PRESETS: OntologyPreset[] = [
  {
    key: "team",
    label: "Team",
    doc: {
      id: "team@1",
      parts: {
        prose: {
          entities: [
            { name: "Person", attributes: ["role"], examples: ["Alice", "Bob"] },
            { name: "Organization", examples: ["Acme Corp"] },
            { name: "Project", attributes: ["language"], examples: ["Ravel"] },
          ],
          relations: [
            { name: "WORKS_AT", from: ["Person"], to: ["Organization"], at_most_one_out: true },
            { name: "LEADS", from: ["Person"], to: ["Project"] },
            { name: "DEPENDS_ON", from: ["Project"], to: ["Project"] },
          ],
        },
      },
    },
  },
  {
    key: "infra",
    label: "Infra",
    doc: {
      id: "infra@1",
      parts: {
        prose: {
          entities: [
            { name: "Service", attributes: ["port", "owner"], examples: ["billing-api"] },
            { name: "Database", attributes: ["engine"], examples: ["orders-pg"] },
            { name: "Cluster", attributes: ["region"], examples: ["prod-eu"] },
          ],
          relations: [
            { name: "RUNS_ON", from: ["Service"], to: ["Cluster"] },
            { name: "READS_FROM", from: ["Service"], to: ["Database"] },
            { name: "CALLS", from: ["Service"], to: ["Service"], both_ways: true },
          ],
        },
      },
    },
  },
  {
    key: "contract",
    label: "Contract",
    doc: {
      id: "contract@1",
      parts: {
        prose: {
          entities: [
            { name: "Party", attributes: ["jurisdiction"] },
            { name: "Agreement", attributes: ["effective_date", "term"] },
            { name: "Obligation", attributes: ["deadline"] },
          ],
          relations: [
            { name: "SIGNS", from: ["Party"], to: ["Agreement"] },
            { name: "BOUND_BY", from: ["Party"], to: ["Obligation"] },
            { name: "GOVERNS", from: ["Agreement"], to: ["Obligation"] },
          ],
        },
      },
    },
  },
]

export const DEFAULT_ONTOLOGY = JSON.stringify(ONTOLOGY_PRESETS[0].doc, null, 2)

export const MODEL_PRESETS = [
  { label: "Ollama", endpoint: "http://127.0.0.1:11434/v1", model: "qwen3.5:9b-mlx" },
  { label: "OpenAI", endpoint: "https://api.openai.com/v1", model: "gpt-4o-mini" },
  { label: "DeepSeek", endpoint: "https://api.deepseek.com/v1", model: "deepseek-chat" },
] as const

export interface SampleSpec {
  id: string
  label: string
  filename: string
  kind: SourceKind
  instantRun: boolean
  presetKey?: string
  content: string
}

export const QUICK_SAMPLES: SampleSpec[] = [
  {
    id: "platform-json",
    label: "platform.json",
    filename: "platform_topology.json",
    kind: "SOURCE_KIND_GRAPH",
    instantRun: true,
    content: JSON.stringify(
      {
        nodes: [
          { id: "org:northstar", type: "Organization", name: "Northstar Labs", summary: "Northstar Labs operates distributed AI infrastructure across EU and US regions." },
          { id: "team:core", type: "Team", name: "Core Storage", summary: "Core Storage owns CortexDB, indexing pipelines, and replication." },
          { id: "team:graph", type: "Team", name: "Knowledge Graph", summary: "Knowledge Graph builds Alchemy extraction and verification services." },
          { id: "person:alice", type: "Person", name: "Alice Chen", summary: "Alice Chen is Principal Architect leading the Core Storage team." },
          { id: "person:bob", type: "Person", name: "Bob Lindqvist", summary: "Bob Lindqvist leads Alchemy and knowledge verification." },
          { id: "person:clara", type: "Person", name: "Clara Novak", summary: "Clara Novak operates production clusters eu-west-1 and us-east-1." },
          { id: "svc:alchemy", type: "Service", name: "alchemy-svc", summary: "Stateless gRPC and REST extraction pipeline for prose, DDL, CSV, DOCX, and XLSX." },
          { id: "svc:cortexdb", type: "Service", name: "cortexdb-grpc", summary: "Local-first vector, graph, and RDF memory engine with WAL replication." },
          { id: "svc:gateway", type: "Service", name: "edge-gateway", summary: "Terminates TLS, enforces bearer tokens, and proxies gRPC and SSE streams." },
          { id: "cluster:eu", type: "Cluster", name: "k3s-eu-west-1", summary: "Primary European production k3s cluster running 6 bare-metal nodes." },
          { id: "db:pg-jobs", type: "Database", name: "postgres-jobs", summary: "Shared Postgres 17 backing alchemy job leases, model budgets, and extraction cache." },
          { id: "db:cortex-main", type: "Database", name: "cortex-brain.db", summary: "Primary SQLite+HNSW brain storing verified entities, provenance, and chunks." },
        ],
        edges: [
          { from: "team:core", to: "org:northstar", type: "PART_OF" },
          { from: "team:graph", to: "org:northstar", type: "PART_OF" },
          { from: "person:alice", to: "team:core", type: "LEADS" },
          { from: "person:bob", to: "team:graph", type: "LEADS" },
          { from: "person:alice", to: "svc:cortexdb", type: "OWNS" },
          { from: "person:bob", to: "svc:alchemy", type: "OWNS" },
          { from: "svc:gateway", to: "svc:alchemy", type: "ROUTES_TO" },
          { from: "svc:alchemy", to: "db:pg-jobs", type: "STORES_IN" },
          { from: "svc:cortexdb", to: "db:cortex-main", type: "STORES_IN" },
          { from: "svc:alchemy", to: "cluster:eu", type: "RUNS_ON" },
          { from: "svc:cortexdb", to: "cluster:eu", type: "RUNS_ON" },
          { from: "person:clara", to: "cluster:eu", type: "OPERATES" },
        ],
      },
      null,
      2,
    ),
  },
  {
    id: "shop-sql",
    label: "shop.sql",
    filename: "shop.sql",
    kind: "SOURCE_KIND_DDL",
    instantRun: true,
    content: `CREATE TABLE organizations (
    id BIGINT PRIMARY KEY,
    name TEXT NOT NULL
);

CREATE TABLE users (
    id BIGINT PRIMARY KEY,
    org_id BIGINT NOT NULL REFERENCES organizations(id),
    email TEXT NOT NULL
);

CREATE TABLE orders (
    id BIGINT PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id),
    total_cents INT NOT NULL
);

CREATE TABLE order_items (
    id BIGINT PRIMARY KEY,
    order_id BIGINT NOT NULL REFERENCES orders(id),
    sku TEXT NOT NULL,
    qty INT NOT NULL
);
`,
  },
  {
    id: "team-md",
    label: "team.md",
    filename: "team.md",
    kind: "SOURCE_KIND_DOCUMENT",
    instantRun: false,
    presetKey: "team",
    content: `# Core Platform

Alice works at Northstar Labs and leads Ravel (written in Go).
Bob works at Northstar Labs and leads Tessera.
Ravel depends on Tessera for storage indexing.
`,
  },
  {
    id: "services-csv",
    label: "services.csv",
    filename: "services.csv",
    kind: "SOURCE_KIND_TABULAR",
    instantRun: false,
    presetKey: "infra",
    content: `id,name,owner,cluster_id
svc-api,Gateway API,Alice,eu-prod-1
svc-billing,Billing Worker,Bob,eu-prod-1
svc-search,Search Indexer,Alice,us-prod-1
`,
  },
]
