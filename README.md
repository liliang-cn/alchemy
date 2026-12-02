# alchemy

Turns files into a knowledge graph an LLM agent can query. Every entity and
every edge says which file, which chunk and which producer it came from, and
whether a source stated it or a model inferred it.

alchemy sits between an LLM/agent system and a graph store. It extracts and
checks; it does not store. The graph comes back as JSON, and the connectors
write it into a store you already run.

```
files ──► alchemy ──► JSON graph ──► neo4j · pgvector · qdrant · cortexdb · dgraph · rdf ──► alchemy-mcp ──► any MCP client
          (extract,                   (connectors/)                                            (eight read tools)
           verify, review)
```

## What goes in

| `kind` | Examples | How it is read |
|---|---|---|
| `SOURCE_KIND_DDL` | `CREATE TABLE` scripts | parsed, no model |
| `SOURCE_KIND_TABULAR` | CSV | header-and-rows mapping |
| `SOURCE_KIND_GRAPH` | an existing graph | imported as stated |
| `SOURCE_KIND_DOCUMENT` | Markdown, text, HTML, PDF | LLM extraction under an ontology; scanned pages need an OCR model or are reported unread |

Every result carries the numbers needed to distrust it: deterministic vs
inferred edges, ontology violations, chunks that produced nothing, guessed
mappings, model calls and tokens. Two sources that disagree stop the job at
`JOB_STATE_NEEDS_REVIEW` until a person decides.

## The pipeline

```
upload ─► job ─► extract ─► verify ─► review ─► result ─► alchemy-load ─► store ─► alchemy-mcp
                                        │                                  (cortexdb, neo4j, …)
                                        └─ /ui: each record beside the passage it came from
```

## Run it

```sh
go build ./cmd/alchemy
head -c 24 /dev/urandom | base64 > token && chmod 600 token
./alchemy -addr 127.0.0.1:7431 -http-addr 127.0.0.1:7432 -token-file token
```

gRPC listens on `-addr`, the REST gateway and the browser view on `-http-addr`.
Jobs live in memory and expire after an hour.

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
      "options": {"temperature": "0", "timeout": "300s"}
    }
  }
}
```

`models.embedder` (vectors for chunks) and `models.ocr` (scanned pages) are
optional. `chunking` takes a strategy (`fixed`, `sentence`, `paragraph`,
`heading`, `semantic`, `whole`), a size and an overlap; empty means heading,
then paragraph, then fixed.

### The ontology

```json
{
  "id": "team@1",
  "parts": {
    "prose": {
      "entities": [
        {"name": "Person"},
        {"name": "Project", "attributes": ["language"]},
        {"name": "Organization"}
      ],
      "relations": [
        {"name": "LEADS",      "from": ["Person"],  "to": ["Project"]},
        {"name": "WORKS_AT",   "from": ["Person"],  "to": ["Organization"], "at_most_one_out": true},
        {"name": "DEPENDS_ON", "from": ["Project"], "to": ["Project"]}
      ]
    }
  }
}
```

- `id` must be `name@version`; it is stamped on every record it checked.
- Part names are fixed: `prose` (documents, the default), `schema` (DDL),
  `tabular` (CSV), `code` (source). A job names one part and is extracted and
  checked against that vocabulary only.
- Relations may also declare `both_ways` and `at_most_one_in`.

### Look at it

Open `http://127.0.0.1:7432/ui/` and sign in with the token. The home page
lists the service's jobs with their state and open review items, and starts a
new one: drop files, pick the kind, the model endpoint and the ontology, tick
"Review every record", run. A model key typed there goes to that one job.

A job's page draws the graph and shows, for any record, its provenance and the
passage it was read from with the record's names highlighted. A held job's
queue sits beside it: accept (`A`), reject (`R`), edit, `J`/`K` to move. On a
delivered job, `Correct` states a corrected record that retires the old one,
and `Assert` adds a fact no document states, stamped with who and when.

The view is a React app in `web/`, built into `web/dist` and embedded in the
binary, so nothing is fetched at run time. After changing `web/src`:

```sh
make web                                    # pnpm install + build into web/dist
cd web && ALCHEMY_HTTP=http://127.0.0.1:7432 pnpm dev   # live reload on :43529
```

### Review

By default only what something flagged reaches a person: conflicts, ontology
violations, guessed mappings, possible duplicates, and records the model
itself scored below `review.min_confidence`. A clean run reaches nobody.

To sign off every line, as a controlled document needs, turn on `all_inferred`:

```json
"review": {"enabled": true, "all_inferred": true}
```

Every model-inferred record is queued as `unchecked` and the job is held until
each one is accepted, rejected or edited. Records a schema, a table or a
person stated pass straight through. Each queue item carries the source
passage, so the reviewer compares the record with what the document said:
in `/ui`, or through the API below. Accepted records carry the reviewer in
`provenance.reviewed_by`; rejected ones are not delivered.

### Review and assertions

| Call | REST |
|---|---|
| open questions of a job | `GET /v1/jobs/{id}/findings` |
| decide one | `POST /v1/jobs/{id}/decisions` |
| state a fact | `POST /v1/assertions` |
| progress and cost as a stream | `GET /v1/jobs/{id}/events` |

The full service is `proto/alchemy/v1/alchemy.proto`.

## Put it in a store

From the command line, once a job has succeeded:

```sh
go build -o alchemy-load ./mcp/cmd/alchemy-load
ALCHEMY_TOKEN_FILE=token ./alchemy-load -addr 127.0.0.1:7431 -job <job id> \
  -store cortexdb -uri graph.db -load team-v1
```

`-wait 10m` waits for a running job. A job still held for review is refused,
not loaded. Store credentials come from the same `ALCHEMY_MCP_*` variables
alchemy-mcp reads.

From Go:

```sh
go get github.com/liliang-cn/alchemy/connectors
```

```go
l, _ := neo4j.Open(ctx, uri, user, pass, neo4j.Options{RunID: "nightly-01"})
sink.Load(ctx, l, result, sink.Options{Load: "nightly-01"})

var r recall.Reader = l                       // the same eight questions on every store
r.Find(ctx, "nightly-01", "ravel", 10)
```

`neo4j`, `pgvector`, `qdrant` (with `-collection`), `cortexdb`, `dgraph` and `rdf` each implement
`sink.Sink` and `recall.Reader`. CortexDB is a single SQLite file, which makes
it the easiest way to carry a graph to another machine; `rdf` writes standard
RDF that other graph tools read.

## Give it to an agent

```sh
go build -o alchemy-mcp ./mcp/cmd/alchemy-mcp
claude mcp add --scope local alchemy /path/to/alchemy-mcp \
  -store cortexdb -uri /path/to/graph.db -load nightly-01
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

The tools do not depend on which LLM is asking.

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

Every case in both suites is a wrong answer that reached production.

## Modules

```sh
go get github.com/liliang-cn/alchemy             # service, pkg/recall
go get github.com/liliang-cn/alchemy/connectors  # the six stores
go get github.com/liliang-cn/alchemy/mcp         # MCP server
```

## Environment

Service: `ALCHEMY_TOKEN_FILE` `ALCHEMY_ADDR` `ALCHEMY_HTTP_ADDR` `ALCHEMY_RULES`.
MCP: `ALCHEMY_MCP_USER` `ALCHEMY_MCP_PASSWORD` `ALCHEMY_MCP_DSN` `ALCHEMY_MCP_TOKEN`.
Credentials never come from a flag.

Design and the reasoning behind each decision: `DESIGN.md`.

## License

MIT
