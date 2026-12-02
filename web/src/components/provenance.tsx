import { Badge } from "@/components/ui/badge"
import { deterministic, label, type Producer, type Provenance } from "@/lib/api"
import { cn } from "@/lib/utils"

export const PRODUCER_NAME: Record<Producer, string> = {
  PRODUCER_UNSPECIFIED: "unknown",
  PRODUCER_DDL: "ddl",
  PRODUCER_GRAPH_IMPORT: "graph-import",
  PRODUCER_TABULAR: "tabular",
  PRODUCER_LLM_EXTRACT: "llm-extract",
  PRODUCER_HUMAN: "human",
}

export function ProducerBadge({ p }: { p?: Producer }) {
  if (!p) return null
  const cls =
    p === "PRODUCER_LLM_EXTRACT"
      ? "border-orange-200 bg-orange-50 text-orange-700"
      : p === "PRODUCER_HUMAN"
        ? "border-emerald-200 bg-emerald-50 text-emerald-700"
        : deterministic(p)
          ? "border-blue-200 bg-blue-50 text-blue-700"
          : ""
  return (
    <Badge variant="outline" className={cn("font-mono text-[11px]", cls)}>
      {PRODUCER_NAME[p] ?? label(p)}
    </Badge>
  )
}

export function ProvenanceTable({ p }: { p?: Provenance }) {
  if (!p) return null
  const rows: [string, string | number | undefined][] = [
    ["source", p.source],
    ["chunk", p.source && p.chunk >= 0 ? p.chunk : undefined],
    ["model", p.model],
    ["ontology", p.ontology],
    ["confidence", p.confidence ? p.confidence.toFixed(2) : undefined],
    ["reviewed by", p.reviewed_by],
    ["stated by", p.by],
    ["at", p.at],
    ["rule set", p.rule_set],
    ["ruled by", p.ruled_by],
  ]
  return (
    <dl className="grid grid-cols-[96px_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-xs">
      <dt className="text-muted-foreground">producer</dt>
      <dd>
        <ProducerBadge p={p.producer} />
      </dd>
      {rows
        .filter(([, v]) => v !== undefined && v !== "")
        .map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="font-mono break-all">{v}</dd>
          </div>
        ))}
    </dl>
  )
}
