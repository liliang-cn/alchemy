# alchemy

Turns files into a verifiable knowledge graph an LLM agent can query. Every entity and relation carries provenance (source, chunk, locator, quote, producer) and distinguishes stated facts from model-inferred ones.

alchemy extracts, verifies, and holds disagreements for human review; it does not store graphs. Outputs are JSON, loaded into your store via `connectors/`.

```
files ──► alchemy (extract · verify · review) ──► JSON graph ──► connectors (cortexdb · neo4j · pgvector · qdrant · dgraph · rdf) ──► MCP / Agent
```

## Inputs

| `kind` | Formats | How it is read |
|---|---|---|
| `SOURCE_KIND_DDL` | SQL `CREATE TABLE` | deterministic parser, no LLM |
| `SOURCE_KIND_TABULAR` | CSV, TSV, `.xlsx` (single, named, or `*` multi-sheet; `header_row` / `auto_header`; `fill_merged`) | header-and-rows mapping |
| `SOURCE_KIND_GRAPH` | Graph JSON | imported as stated |
| `SOURCE_KIND_DOCUMENT` | Markdown, text, HTML, PDF, `.docx`, `.pptx`, PNG / JPEG / WebP | LLM extraction under an ontology + JSON Schema; scanned pages, standalone images, and optional `ocr_mixed_media` use OCR or report `Unread` |

Every result reports the numbers needed to audit it: deterministic vs. inferred counts, ontology violations, unverified quotes, duplicates (including CJK affix detection), unread spans, model calls, and tokens. Conflicts stop the job at `JOB_STATE_NEEDS_REVIEW` until decided.

## Quickstart

### Zero-server CLI

```sh
go build ./cmd/alchemy

# Deterministic DDL or graph JSON (no LLM)
./alchemy run shop.sql -out graph.json

# Document extraction with any OpenAI-compatible endpoint
./alchemy run docs/arch.md -ontology team.json \
  -known-entities registry.json -ocr-mixed \
  -llm-model qwen3.5:9b-mlx -llm-endpoint http://127.0.0.1:11434/v1 -out arch.json

# Multi-sheet Excel with merged cells and banner auto-skip
./alchemy run bom.xlsx -sheet '*' -auto-header -fill-merged -out bom.json

# Diff two compiled graphs
./alchemy diff arch-v1.json arch-v2.json
```

### Server & Web UI

```sh
head -c 24 /dev/urandom | base64 > token && chmod 600 token
./alchemy -addr 127.0.0.1:7431 -http-addr 127.0.0.1:7432 -token-file token
```

- **gRPC**: `127.0.0.1:7431` · **REST gateway & Workbench UI**: `http://127.0.0.1:7432/ui/`
- **Docker**: `docker compose up --build` (UI on `:47432/ui/`), or `--profile postgres` for durable cluster mode (`-store postgres`, `ALCHEMY_STORE_DSN`).
- **Workbench**: 3D/2D LiveView, live SSE job stream, side-by-side Diff, Visual Ontology Builder, Proposal promotion (`ontology@v+1`), and review queue (`A` accept / `R` reject).

## Ontology & Extraction

Document jobs require an ontology (`name@version`) and a per-job LLM endpoint (alchemy stores no credentials).

```json
{
  "id": "factory@1",
  "parts": {
    "prose": {
      "entities": [
        {"name": "Equipment", "attributes": ["power_kw"]},
        {"name": "Press", "supers": ["Equipment"], "examples": ["HP-101"]},
        {"name": "Part", "examples": ["Crankshaft"]}
      ],
      "relations": [
        {"name": "PROCESSES", "from": ["Equipment"], "to": ["Part"]},
        {"name": "LOCATED_IN", "from": ["Equipment"], "to": ["Hall"], "at_most_one_out": true}
      ]
    }
  }
}
```

- **Parts**: `prose` (default), `schema`, `tabular`, `code` — strictly isolated per job.
- **Inheritance (`supers`)**: Subtypes inherit parent attributes and satisfy parent `from`/`to` relation constraints.
- **Temporal & Grounding**:
  - `known_entities`: Pass authoritative IDs/names/aliases to ground extracted entities and surface matches during verification.
  - `valid_from` / `valid_to`: Non-overlapping validity periods avoid false `at_most_one_in/out` cardinality conflicts.
  - `quote` & `locator`: Verifier checks extracted quotes deterministically against source chunks (`VIOLATION_KIND_UNVERIFIED_QUOTE`) while preserving PDF page ranges / slide numbers.
  - `base_job_id` + `reuse_across_ontology`: Incremental re-extraction reuses unchanged chunks without re-calling the LLM, if the same model read them with the same prompt.
- **Structured output**: `response_format` defaults to `"auto"` (ontology-derived JSON Schema with automatic `json_object` fallback).

## Core API

Full contract: [proto/alchemy/v1/alchemy.proto](proto/alchemy/v1/alchemy.proto)

| Action | REST |
|---|---|
| Upload source | `POST /v1/sources?name=…&kind=…` |
| Create / list / get job | `POST /v1/jobs`, `GET /v1/jobs`, `GET /v1/jobs/{id}` |
| Stream progress (JSONL / SSE) | `GET /v1/jobs/{id}/events` |
| Get / stream result | `GET /v1/jobs/{id}/result`, `GET /v1/jobs/{id}/result:stream` |
| Diff two jobs | `GET /v1/jobs/{base_job_id}/diff/{head_job_id}` |
| Review findings & decisions | `GET /v1/jobs/{id}/findings`, `POST /v1/jobs/{id}/decisions` |
| Human assertion | `POST /v1/assertions` |
| Extend ontology from proposals | `POST /v1/ontologies:extend` |

## Load Into a Store

```sh
go build -o alchemy-load ./mcp/cmd/alchemy-load
ALCHEMY_TOKEN_FILE=token ./alchemy-load -addr 127.0.0.1:7431 -job <job-id> \
  -store cortexdb -uri graph.db -load team-v1
```

Go library (`neo4j`, `pgvector`, `qdrant`, `cortexdb`, `dgraph`, `rdf`):

```go
l, _ := cortexdb.Open("graph.db", cortexdb.Options{})
sink.Load(ctx, l, result, sink.Options{Load: "nightly-01"})

var r recall.Reader = l
r.Find(ctx, "nightly-01", "HP-101", 10)
```

## Agents & MCP

### MCP (`alchemy-mcp` — stdio or Streamable HTTP)

```sh
cd mcp && go build -o ../alchemy-mcp ./cmd/alchemy-mcp

# Zero-DB (local JSON or live job)
./alchemy-mcp -file graph.json
./alchemy-mcp -alchemy-http http://127.0.0.1:7432 -job <job-id>

# Store-backed or Streamable HTTP
./alchemy-mcp -store cortexdb -uri graph.db -load nightly-01
./alchemy-mcp -file graph.json -http 127.0.0.1:47320
```

Exposes 8 read-only tools (`graph_find`, `graph_types`, `graph_of_type`, `graph_describe`, `graph_claims`, `graph_contributors`, `graph_cite`, `graph_open_questions`) plus the `alchemy_grounding_rules` prompt.

### CLI, Skill & Harnesses

```sh
./alchemy query graph.json find "gateway"
./alchemy tools -format openai        # or anthropic / raw
```

- Agent Skill: [skills/alchemy/SKILL.md](skills/alchemy/SKILL.md)
- Python harness: [examples/python-harness/agent.py](examples/python-harness/agent.py)
- Go harness (`agent-go` + `CortexDB`): [examples/kgagent](examples/kgagent/cmd/cortexagent/main.go)

## Modules & Environment

```sh
go get github.com/liliang-cn/alchemy             # core, pipeline, pkg/diff, pkg/recall, pkg/agenttool
go get github.com/liliang-cn/alchemy/connectors  # six store connectors + conformance suites
go get github.com/liliang-cn/alchemy/mcp         # alchemy-mcp & alchemy-load
```

- **Service**: `ALCHEMY_TOKEN` / `ALCHEMY_TOKEN_FILE`, `ALCHEMY_ADDR`, `ALCHEMY_HTTP_ADDR`, `ALCHEMY_SPOOL`, `ALCHEMY_RULES`, `ALCHEMY_CAPACITY`, `ALCHEMY_MODEL_CONCURRENCY`, `ALCHEMY_EXTRACT_CACHE`
- **Postgres**: `ALCHEMY_STORE=postgres`, `ALCHEMY_STORE_DSN` / `ALCHEMY_STORE_DSN_FILE`, `ALCHEMY_STORE_SCHEMA`
- **Loader / MCP**: `ALCHEMY_MCP_USER`, `ALCHEMY_MCP_PASSWORD`, `ALCHEMY_MCP_DSN`, `ALCHEMY_MCP_TOKEN`

## License

MIT
