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

export function TemporalBadge({ validFrom, validTo, className }: { validFrom?: string; validTo?: string; className?: string }) {
  if (!validFrom && !validTo) return null
  const text = validFrom && validTo ? `${validFrom} → ${validTo}` : validFrom ? `from ${validFrom}` : `until ${validTo}`
  return (
    <Badge variant="outline" className={cn("border-sky-200 bg-sky-50 font-mono text-[10px] text-sky-800", className)}>
      {text}
    </Badge>
  )
}

export function ProvenanceTable({
  p,
  locator,
  validFrom,
  validTo,
}: {
  p?: Provenance
  locator?: string
  validFrom?: string
  validTo?: string
}) {
  if (!p && !locator && !validFrom && !validTo) return null
  const rows: [string, string | number | undefined][] = [
    ["source", p?.source],
    ["chunk", p?.source && p.chunk >= 0 ? p.chunk : undefined],
    ["model", p?.model],
    ["ontology", p?.ontology],
    ["confidence", p?.confidence ? p.confidence.toFixed(2) : undefined],
    ["reviewed by", p?.reviewed_by],
    ["stated by", p?.by],
    ["at", p?.at],
    ["rule set", p?.rule_set],
    ["ruled by", p?.ruled_by],
  ]
  return (
    <dl className="grid grid-cols-[96px_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-xs">
      {p?.producer && (
        <div className="contents">
          <dt className="text-muted-foreground">producer</dt>
          <dd>
            <ProducerBadge p={p.producer} />
          </dd>
        </div>
      )}
      {locator && (
        <div className="contents">
          <dt className="text-muted-foreground">locator</dt>
          <dd>
            <Badge variant="outline" className="border-slate-200 bg-slate-50 font-mono text-[10px] text-slate-700">
              {locator}
            </Badge>
          </dd>
        </div>
      )}
      {(validFrom || validTo) && (
        <div className="contents">
          <dt className="text-muted-foreground">valid</dt>
          <dd>
            <TemporalBadge validFrom={validFrom} validTo={validTo} />
          </dd>
        </div>
      )}
      {p?.quote && (
        <div className="contents">
          <dt className="text-muted-foreground">quote</dt>
          <dd>
            <blockquote className="rounded-r border-l-2 border-emerald-500 bg-emerald-50/60 px-2 py-1 text-[11px] leading-snug text-foreground break-words">
              “{p.quote}”
            </blockquote>
          </dd>
        </div>
      )}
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
