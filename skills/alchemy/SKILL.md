---
name: alchemy
description: Compile files (SQL DDL, Markdown/PDF/DOCX, CSV/XLSX, Graph JSON) into verifiable knowledge graphs, diff graph snapshots, and answer multi-hop questions with strict [source#chunk] provenance using Alchemy CLI or alchemy-mcp.
---

# Alchemy Knowledge Graph Skill

Use Alchemy whenever a task requires:
1. Compiling unstructured or structured files into a provenanced knowledge graph (`alchemy run`).
2. Detecting entity, attribute, or relation changes between two graph snapshots (`alchemy diff`).
3. Answering multi-hop questions strictly from verified graph facts with citations (`alchemy-mcp` or `alchemy query`).

## Mode A: Using MCP (`alchemy-mcp`)

If the `alchemy` MCP server is connected, prefer its eight read-only tools directly:
- `graph_types` — call **first** to see entity kinds and exact counts.
- `graph_find` — find anchor entity IDs by name substring.
- `graph_of_type` — list all entities of an exact type (pass count from `graph_types` as `limit`).
- `graph_describe` — inspect full attributes, aliases, asserter, date, and provenance of one entity.
- `graph_claims` — walk 1 hop out in both directions; continue multi-hop walks using the returned `(ids: from -> to)` rather than searching neighbour names again.
- `graph_contributors` — check whether multiple sources were joined into one entity node.
- `graph_cite` — quote the exact passage and byte offsets for a `[source#chunk]` marker. Omit `chunk` for chunkless `[source]` markers.
- `graph_open_questions` — call **before finishing** (with no argument) to check unresolved duplicate/identity findings.

Zero-DB MCP connection options:
```sh
# Directly over a compiled JSON graph (no database required)
alchemy-mcp -file graph.json

# Directly over a finished job on a running Alchemy server
ALCHEMY_TOKEN_FILE=token alchemy-mcp -alchemy-http http://127.0.0.1:7432 -job <job-id>

# Streamable HTTP transport for remote/container harnesses
alchemy-mcp -file graph.json -http 127.0.0.1:47320
```

## Mode B: Using the CLI Harness (`alchemy`)

When working in a shell/sandbox without MCP, use the single `alchemy` binary:

```sh
# 1. Compile files locally (zero server)
alchemy run schema.sql -out graph.json
alchemy run docs/arch.md -ontology team.json \
  -llm-model qwen3.5:9b-mlx -llm-endpoint http://127.0.0.1:11434/v1 -out arch.json

# 2. Diff two graph snapshots
alchemy diff v1.json v2.json
alchemy diff -json v1.json v2.json

# 3. Query a local graph JSON (or live server job via -http URL -job ID)
alchemy query graph.json types
alchemy query graph.json find "gateway"
alchemy query graph.json claims "svc:gateway"
alchemy query graph.json describe "svc:gateway"
alchemy query graph.json contributors "svc:gateway"
alchemy query graph.json cite "arch.md" 0
alchemy query graph.json open-questions

# 4. Forward raw LLM tool calls directly
alchemy query -file graph.json -args '{"id":"svc:gateway"}' graph_claims

# 5. Export tool schemas + system prompt for custom Python/TS harnesses
alchemy tools -format openai      # or anthropic / raw
```

## Non-Negotiable Grounding Rules

1. **Answer ONLY from tool outputs.** If the graph does not state something, say it does not say.
2. **Cite every statement** as `[source#chunk]` (or `[source]` for deterministic/chunkless records).
3. **Distinguish `stated` vs `inferred`**: explicitly state whether conclusions rely on deterministic `stated` records (SQL DDL, graph imports, human assertions) or LLM `inferred` records from prose.
4. **Check `open-questions` before concluding**: if an unresolved duplicate/identity question touches the subject, surface the ambiguity instead of choosing a side.
5. **Verify multi-source joins**: when answering critical ownership or identity questions, check `contributors` to confirm whether two sources corroborated a full name or silently joined on a bare first name.
