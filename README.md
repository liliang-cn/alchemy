# alchemy

Turns files into a knowledge graph an LLM agent can query. Every entity and
every edge says which file, which chunk and which producer it came from, and
whether a source stated it or a model inferred it.

alchemy sits between an LLM/agent system and a graph store. It extracts and
checks; it does not store. The graph comes back as JSON, and the connectors
write it into a store you already run.

```
files ──► alchemy ──► JSON graph ──► neo4j · pgvector · qdrant · cortexdb · dgraph · rdf ──► alchemy-mcp / agent-go
          (extract,                   (connectors/)                                            (8 read tools)
           verify, review)
```

## What goes in

| `kind` | Examples | How it is read |
|---|---|---|
| `SOURCE_KIND_DDL` | `CREATE TABLE` SQL scripts | deterministic parser, no model |
| `SOURCE_KIND_TABULAR` | CSV, TSV, Excel (`.xlsx`, named sheet or first sheet) | header-and-rows mapping |
| `SOURCE_KIND_GRAPH` | an existing graph JSON | imported as stated |
| `SOURCE_KIND_DOCUMENT` | Markdown, text, HTML, PDF, Word (`.docx`) | LLM extraction under an ontology + JSON Schema; scanned PDFs / image-only `.docx` use OCR or are reported unread |

Every result carries the numbers needed to distrust it: deterministic vs
inferred edges, ontology violations, chunks that produced nothing, guessed
mappings, model calls and tokens. Two sources that disagree stop the job at
`JOB_STATE_NEEDS_REVIEW` until a person decides.

## The pipeline

```
upload ─► job ─► extract ─► verify ─► review ─► embed (optional) ─► result ─► alchemy-load ─► store ─► agent / MCP
                                        │                                                      (cortexdb, neo4j, …)
                                        └─ /ui: 3D/2D LiveView, SSE timeline, provenance & review queue
```

## Run it

### Zero-server CLI (`alchemy run` & `alchemy diff`)

Compile local files straight into a verifiable JSON graph with no daemon, token, or database:

```sh
go build ./cmd/alchemy

# Deterministic DDL or graph JSON (no LLM needed)
./alchemy run shop.sql -out graph.json

# Document extraction with an OpenAI-compatible model (e.g. Ollama)
./alchemy run docs/arch.md -ontology team.json \
  -llm-model qwen3.5:9b-mlx -llm-endpoint http://127.0.0.1:11434/v1 -out arch.json

# Diff two compiled graphs (entity additions/removals/attribute changes & relation changes)
./alchemy diff arch-v1.json arch-v2.json
./alchemy diff -json arch-v1.json arch-v2.json
```

### Single node server (in-memory)

```sh
head -c 24 /dev/urandom | base64 > token && chmod 600 token
./alchemy -addr 127.0.0.1:7431 -http-addr 127.0.0.1:7432 -token-file token
```

gRPC listens on `-addr`, the REST gateway and the browser workbench on `-http-addr` (`./alchemy serve …` is an equivalent alias).
In-memory jobs expire after an hour.

### Docker / Compose

```sh
docker compose up --build                    # UI on http://127.0.0.1:47432/ui/
docker compose --profile postgres up --build # durable Postgres-backed cluster
```

### Durable / multi-node cluster (Postgres)

Pass `-store postgres` with a DSN from `ALCHEMY_STORE_DSN` or `-store-dsn-file`
(`ALCHEMY_STORE_DSN_FILE`). A single shared `pgxpool` backs job leases,
cluster-wide model concurrency budgets and the content-addressed extraction cache:

```sh
ALCHEMY_STORE_DSN='postgres://user:pass@host:5432/alchemy' \
  ./alchemy -addr 0.0.0.0:7431 -http-addr 0.0.0.0:7432 \
    -token-file token -store postgres -store-schema alchemy
```

### No model: a schema

```sh
H="Authorization: Bearer $(cat token)"; B=http://127.0.0.1:7432

curl -s -H "$H" -H 'Content-Type: application/octet-stream' --data-binary @shop.sql \
  "$B/v1/sources?name=shop.sql&kind=SOURCE_KIND_DDL&media_type=application/sql"
# {"id":"f06a…", …}

curl -s -H "$H" -d '{"source_ids":["f06a…"],"part":"schema"}' $B/v1/jobs
# {"id":"01e3…","state":"JOB_STATE_PENDING", …}

curl -s -H "$H" $B/v1/jobs/01e3…            # poll until JOB_STATE_SUCCEEDED
curl -s -H "$H" $B/v1/jobs/01e3…/result     # entities, relations, counts, provenance
```

Tables become `Table` nodes and foreign keys become `REFERENCES` edges.

### With a model: a document

A document job needs an ontology and an LLM. Both travel with the job; the
service holds no model configuration and no credentials between jobs. Any
OpenAI-compatible endpoint works, including a local Ollama:

```json
{
  "source_ids": ["<id of team.md>"],
  "part": "prose",
  "ontology": "<the ontology below, as a JSON string>",
  "models": {
    "llm": {
      "name": "qwen3.5:9b-mlx",
      "endpoint": "http://127.0.0.1:11434/v1",
      "api_key": "ollama",
      "options": {"temperature": "0", "timeout": "300s", "response_format": "auto"}
    }
  }
}
```

- **Structured output (`response_format`)**: defaults to `"auto"`, which sends a dynamic `json_schema` derived from the ontology and falls back automatically to `json_object` if an older endpoint rejects `json_schema` with HTTP 400. Set `"json_schema"` or `"json_object"` to force one mode.
- **Optional models**: `models.embedder` (chunk vectors) and `models.ocr` (scanned PDF pages / image-only `.docx`) are optional. If an embedder fails after extraction, the extracted graph is still preserved and unvectored chunks are named in `Result.Unread`.
- **Chunking**: `chunking` takes a strategy (`fixed`, `sentence`, `paragraph`, `heading`, `semantic`, `whole`), a size and an overlap; empty means `heading -> paragraph -> fixed`. Only `semantic` requires `models.embedder`.

### The ontology

```json
{
  "id": "team@1",
  "parts": {
    "prose": {
      "entities": [
        {"name": "Person", "description": "Team member", "attributes": ["role"], "examples": ["Alice", "Bob"]},
        {"name": "Project", "attributes": ["language"], "examples": ["Ravel"]},
        {"name": "Organization", "examples": ["Northstar Labs"]}
      ],
      "relations": [
        {"name": "LEADS",      "from": ["Person"],  "to": ["Project"], "examples": ["Alice LEADS Ravel"]},
        {"name": "WORKS_AT",   "from": ["Person"],  "to": ["Organization"], "at_most_one_out": true},
        {"name": "DEPENDS_ON", "from": ["Project"], "to": ["Project"]}
      ]
    }
  }
}
```

- `id` must be `name@version`; it is stamped on every record it checked.
- Part names are fixed: `prose` (documents, the default), `schema` (DDL),
  `tabular` (CSV/XLSX), `code` (source). A job names one part and is extracted and
  checked against that vocabulary only.
- Entity and relation types support optional `description` and `examples` (rendered into extraction prompts).
- Relations may declare `both_ways`, `at_most_one_in` and `at_most_one_out`.

### Web UI (LiveView Workbench)

Open `http://127.0.0.1:7432/ui/` and sign in with the token.

- **Unified collapsible workbench**: a collapsible left sidebar (`⌘B` / `Ctrl+B`) holds `+ New job` (`N`) and `Diff` above the filterable Jobs list; the right pane switches seamlessly between the animated pipeline overview, the New Job composer, cross-job graph diff, and the selected job's live view.
- **New job composer**: upload files or paste text directly, launch instant no-LLM demos (`Try 3D demo` / `platform.json`, `shop.sql`, `team.md`, `services.csv`), switch model presets (`Ollama`, `OpenAI`, `DeepSeek`), and edit vocabularies in a **Visual Ontology Builder** (`Team`, `Infra`, `Contract` presets) synced live with raw JSON.
- **3D / 2D LiveView, Compare Diff & Ontology Proposals**:
  - Toggle **3D** (`3`) daylight-first Three.js WebGL scene with camera focus flight and **2D** (`2`) views (`Esc` clears selection), filter by entity type, isolate **1-hop** neighborhoods, find & focus nodes, and export results as JSON.
  - **Compare Diff** (`/ui/diff?base=…&head=…`): diff any two succeeded jobs side-by-side — added/removed entities, field-level `before → after` attribute changes, and added/removed relations — reachable from the sidebar `Diff` button or any job header's `Compare` button.
  - **Proposals promotion** (`/ui/ontology/extend`): when extraction surfaces undeclared entity or relation types, select proposals in the `Proposals` tab to generate `ontology@v+1` and jump straight into `+ New job` with the extended ontology prefilled.
  - Running jobs stream live pipeline stages (`read -> extract -> verify -> review -> embed`), model calls, token counts and conflicts over SSE (`/ui/jobs/{id}/events`), viewable anytime in the `Live` tab.
  - Held jobs present the review queue beside the graph with passage highlights (`A` accept, `R` reject, edit, `J`/`K` navigate), plus `Correct` and `Assert` on finished jobs.

The UI is a React + Three.js app in `web/`, built into `web/dist` and embedded
in the Go binary (fully offline, zero CDN requests). After changing `web/src`:

```sh
make web                                               # pnpm install + build into web/dist
cd web && ALCHEMY_HTTP=http://127.0.0.1:7432 pnpm dev  # live reload
```

### Review and assertions

By default only flagged items reach a person: conflicts, ontology violations,
guessed mappings, possible duplicates, and records below `review.min_confidence`.
To require sign-off on every inferred record, set:

```json
"review": {"enabled": true, "all_inferred": true}
```

| Call | REST |
|---|---|
| open questions of a job | `GET /v1/jobs/{id}/findings` |
| decide one | `POST /v1/jobs/{id}/decisions` |
| state a fact | `POST /v1/assertions` |
| progress, cost & conflicts stream (JSONL or SSE) | `GET /v1/jobs/{id}/events` |

The full service definition is [proto/alchemy/v1/alchemy.proto](proto/alchemy/v1/alchemy.proto).

## Put it in a store

From the command line, once a job has succeeded:

```sh
go build -o alchemy-load ./mcp/cmd/alchemy-load
ALCHEMY_TOKEN_FILE=token ./alchemy-load -addr 127.0.0.1:7431 -job <job id> \
  -store cortexdb -uri graph.db -load team-v1
```

`-wait 10m` waits for a running job. A job still held for review is refused,
not loaded. Store credentials come from the same `ALCHEMY_MCP_*` variables
`alchemy-mcp` reads.

From Go:

```sh
go get github.com/liliang-cn/alchemy/connectors
```

```go
l, _ := cortexdb.Open("graph.db", cortexdb.Options{})
sink.Load(ctx, l, result, sink.Options{Load: "nightly-01"})

var r recall.Reader = l                       // the same eight questions on every store
r.Find(ctx, "nightly-01", "ravel", 10)
```

`neo4j`, `pgvector`, `qdrant` (with `-collection`), `cortexdb`, `dgraph` and `rdf` each implement
`sink.Sink` and `recall.Reader`. CortexDB is a single SQLite file, which makes
it the easiest way to carry a graph to another machine; `rdf` writes standard
RDF that other graph tools read.

## Give it to an agent or harness

Every succeeded job in the Web UI also has an **`Agent`** button in the header with copy-pasteable MCP, CLI, and Harness snippets pre-filled with that job's ID.

### 1. Via MCP (`alchemy-mcp` — stdio or Streamable HTTP, zero-DB or store-backed)

`alchemy-mcp` exposes the eight read-only recall tools plus the `alchemy_grounding_rules` MCP prompt. It supports three source modes and two transports:

```sh
cd mcp && go build -o ../alchemy-mcp ./cmd/alchemy-mcp

# Zero-DB: serve a local compiled JSON graph directly
claude mcp add --scope local alchemy -- /path/to/alchemy-mcp -file /path/to/graph.json

# Zero-DB: serve a finished job from a live Alchemy server
claude mcp add --scope local alchemy -e ALCHEMY_TOKEN_FILE=/path/to/token -- \
  /path/to/alchemy-mcp -alchemy-http http://127.0.0.1:7432 -job <job-id>

# Store-backed: serve from CortexDB / Neo4j / pgvector / Qdrant / Dgraph / RDF
claude mcp add --scope local alchemy -- /path/to/alchemy-mcp \
  -store cortexdb -uri /path/to/graph.db -load nightly-01

# Streamable HTTP transport (for LangGraph, OpenAI Agents SDK, CrewAI, n8n, containers)
./alchemy-mcp -file graph.json -http 127.0.0.1:47320
```

| Tool | Answers |
|---|---|
| `graph_find` | entities whose name contains this text |
| `graph_types` | every entity type and how many carry it |
| `graph_of_type` | every entity of one type |
| `graph_describe` | one entity whole: fields, aliases, provenance |
| `graph_claims` | every claim one hop out, with who said it |
| `graph_contributors` | which sources had a hand in one node |
| `graph_cite` | the text a claim was extracted from |
| `graph_open_questions` | identity questions nobody has answered |

### 2. Via CLI / Shell Harness (`alchemy query` & `alchemy tools`)

For CLI-first harnesses (Claude Code, Codex, Antigravity, SWE-agent, OpenHands, CI bots) or custom Python/TypeScript/Rust agent loops:

```sh
# Query a local JSON graph (or live job via -http http://127.0.0.1:7432 -job <id>)
./alchemy query graph.json types
./alchemy query graph.json find "gateway"
./alchemy query graph.json claims "svc:gateway"
./alchemy query graph.json open-questions

# Forward raw LLM tool calls directly
./alchemy query -file graph.json -args '{"id":"svc:gateway"}' graph_claims

# Export OpenAI / Anthropic tool schemas + grounding system prompt
./alchemy tools -format openai      # or -format anthropic / -format raw
```

### 3. Drop-in Agent Skill (`skills/alchemy/SKILL.md`)

Install [skills/alchemy/SKILL.md](skills/alchemy/SKILL.md) into Claude Code, Antigravity, Cursor, Codex, or OpenClaw so agents automatically follow Alchemy's `run -> query -> diff` workflow and strict `[source#chunk]` / `stated vs inferred` citation rules.

### 4. Python & Go Agent Harnesses

- **Zero-dependency Python harness** ([examples/python-harness/agent.py](examples/python-harness/agent.py)): loads `alchemy tools -format openai` and runs a grounded tool-calling loop over any OpenAI-compatible endpoint:

```sh
python3 examples/python-harness/agent.py \
  --alchemy ./alchemy --file graph.json \
  --base-url http://127.0.0.1:11434/v1 --model qwen3.5:9b-mlx \
  "Which services run on k3s-eu-west-1 and who owns them?"
```

- **Go `agent-go` + `CortexDB`** ([examples/kgagent/cmd/cortexagent](examples/kgagent/cmd/cortexagent/main.go)) or zero-DB `recall.FromResult` + `agenttool.Graph`:

```sh
cd examples/kgagent
go run ./cmd/cortexagent \
  -alchemy-addr 127.0.0.1:7431 -token-file ../../token \
  -base-url http://127.0.0.1:11434/v1 -model qwen3.5:9b-mlx \
  "If k3s-eu-west-1 goes down, which services, databases and owners are impacted?"
```

## Write a connector

Implement `sink.Sink` and `recall.Reader`, then run the shared suites:

```go
func TestWrites(t *testing.T) {
	sinkconform.Run(t, func(t *testing.T) sink.Sink { return NewMyStore(t) })
}

func TestReads(t *testing.T) {
	recallconform.Run(t, func(t *testing.T) recallconform.Store { return NewMyStore(t) })
}
```

| Package | What it checks |
|---|---|
| `connectors/sinkconform` | ten cases: what a load is |
| `connectors/recallconform` | twelve cases: what the eight primitives answer |
| `connectors/refusable` | the corpus no store may write |
| `connectors/contributions` | the read-side fold every store must agree on |

## Modules

```sh
go get github.com/liliang-cn/alchemy             # service, pipeline, pkg/recall, pkg/agenttool
go get github.com/liliang-cn/alchemy/connectors  # the six stores
go get github.com/liliang-cn/alchemy/mcp         # alchemy-mcp and alchemy-load
```

## Environment

- **Service**: `ALCHEMY_TOKEN` / `ALCHEMY_TOKEN_FILE`, `ALCHEMY_ADDR`, `ALCHEMY_HTTP_ADDR`, `ALCHEMY_SPOOL`, `ALCHEMY_RULES`, `ALCHEMY_CAPACITY`, `ALCHEMY_SWEEP`, `ALCHEMY_MODEL_CONCURRENCY`, `ALCHEMY_EXTRACT_CACHE`
- **Postgres store**: `ALCHEMY_STORE=postgres`, `ALCHEMY_STORE_DSN` / `ALCHEMY_STORE_DSN_FILE`, `ALCHEMY_STORE_SCHEMA`
- **MCP / Loader**: `ALCHEMY_MCP_USER`, `ALCHEMY_MCP_PASSWORD`, `ALCHEMY_MCP_DSN`, `ALCHEMY_MCP_TOKEN`

Credentials never come from a CLI flag.

## License

MIT
