import type { Chunk, Entity, Findings, Producer, Provenance, Relation, ReviewItem, Result } from "./api"

export interface GNode {
  id: string
  name: string
  type: string
  producer?: Producer
  provenance?: Provenance
  entity?: Entity
  item?: ReviewItem
}

export interface GEdge {
  id: string
  from: string
  to: string
  type: string
  key?: string
  producer?: Producer
  provenance?: Provenance
  relation?: Relation
  item?: ReviewItem
}

export interface Model {
  nodes: GNode[]
  edges: GEdge[]
  chunks: Chunk[]
}

export type GRecord =
  | { kind: "entity"; id: string; type: string; name: string; identity: string; provenance?: Provenance }
  | { kind: "relation"; from: string; to: string; type: string; key: string; identity: string; provenance?: Provenance }

export function relationIdentity(r: { from: string; to: string; type: string; key?: string }) {
  const label = r.key ? `${r.type}#${r.key}` : r.type
  return `${r.from} -[${label}]-> ${r.to}`
}

// "person:ada chen" → "ada chen": a placeholder name for a node only an edge names.
const nameOf = (id: string) => id.replace(/^[^:]*:/, "")

// `entity "Ada Chen" (Person) was proposed by …` carries the name a Ref does not.
const quotedName = (summary: string) => /"([^"]+)"/.exec(summary)?.[1]

export function fromResult(res: Result): Model {
  const nodes = new Map<string, GNode>()
  for (const e of res.entities ?? []) {
    nodes.set(e.id, { id: e.id, name: e.name || nameOf(e.id), type: e.type, producer: e.provenance?.producer, provenance: e.provenance, entity: e })
  }
  const edges: GEdge[] = []
  for (const r of res.relations ?? []) {
    for (const end of [r.from, r.to]) {
      if (!nodes.has(end)) nodes.set(end, { id: end, name: nameOf(end), type: "" })
    }
    edges.push({ id: relationIdentity(r), from: r.from, to: r.to, type: r.type, key: r.key, producer: r.provenance?.producer, provenance: r.provenance, relation: r })
  }
  return { nodes: [...nodes.values()], edges, chunks: res.chunks ?? [] }
}

// A held job delivers no graph, so the queue is drawn instead: every record an
// item names, and the endpoints of every relation it names.
export function fromFindings(f: Findings): Model {
  const nodes = new Map<string, GNode>()
  const edges = new Map<string, GEdge>()
  for (const it of f.items ?? []) {
    for (const t of it.targets ?? []) {
      if (t.kind === "REF_KIND_ENTITY" && t.id) {
        const prev = nodes.get(t.id)
        nodes.set(t.id, {
          id: t.id,
          name: (it.targets.length === 1 && quotedName(it.summary)) || prev?.name || nameOf(t.id),
          type: t.type || prev?.type || "",
          producer: t.provenance?.producer,
          provenance: t.provenance,
          item: prev?.item ?? it,
        })
      } else if (t.kind === "REF_KIND_RELATION" && t.from && t.to) {
        for (const end of [t.from, t.to]) {
          if (!nodes.has(end)) nodes.set(end, { id: end, name: nameOf(end), type: "" })
        }
        const id = relationIdentity(t)
        if (!edges.has(id)) {
          edges.set(id, { id, from: t.from, to: t.to, type: t.type, key: t.key, producer: t.provenance?.producer, provenance: t.provenance, item: it })
        }
      }
    }
  }
  return { nodes: [...nodes.values()], edges: [...edges.values()], chunks: [] }
}

export function recordOfNode(n: GNode): GRecord {
  return { kind: "entity", id: n.id, type: n.type, name: n.name, identity: n.id, provenance: n.provenance }
}

export function recordOfEdge(e: GEdge): GRecord {
  return { kind: "relation", from: e.from, to: e.to, type: e.type, key: e.key ?? "", identity: e.id, provenance: e.provenance }
}

export function recordOfItem(it: ReviewItem): GRecord | null {
  if (it.targets?.length !== 1) return null
  const t = it.targets[0]
  if (t.kind === "REF_KIND_ENTITY") {
    return { kind: "entity", id: t.id, type: t.type, name: quotedName(it.summary) ?? nameOf(t.id), identity: t.id, provenance: t.provenance }
  }
  if (t.kind === "REF_KIND_RELATION") {
    return { kind: "relation", from: t.from, to: t.to, type: t.type, key: t.key, identity: relationIdentity(t), provenance: t.provenance }
  }
  return null
}

// The ids an item is about, so selecting a node or edge finds its item.
export function itemKeys(it: ReviewItem): string[] {
  return (it.targets ?? []).map((t) => (t.kind === "REF_KIND_RELATION" ? relationIdentity(t) : t.id)).filter(Boolean)
}

export function chunkFor(chunks: Chunk[], p?: Provenance): Chunk | undefined {
  if (!p) return undefined
  return chunks.find((c) => c.index === p.chunk && (!c.source || c.source === p.source))
}

export function passageFor(chunks: Chunk[], p?: Provenance): string | undefined {
  return chunkFor(chunks, p)?.text
}

// Words worth highlighting for a record: its name, and its endpoints' names.
export function termsOf(r: GRecord | null, names: Map<string, string>): string[] {
  if (!r) return []
  const raw = r.kind === "entity" ? [r.name, nameOf(r.id)] : [names.get(r.from) ?? nameOf(r.from), names.get(r.to) ?? nameOf(r.to)]
  return [...new Set(raw.filter((s) => s && s.length > 1))]
}
