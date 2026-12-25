import { Fragment, useEffect, useMemo, useRef } from "react"

import { Badge } from "@/components/ui/badge"

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")

function highlightTerms(segment: string, termsRe: RegExp | null, keyPrefix: string) {
  if (!termsRe || !segment) return segment
  const parts = segment.split(termsRe)
  return parts.map((p, i) =>
    i % 2 === 1 ? (
      <mark key={`${keyPrefix}-${i}`} className="rounded-sm bg-amber-200/80 px-0.5 text-foreground">
        {p}
      </mark>
    ) : (
      <Fragment key={`${keyPrefix}-${i}`}>{p}</Fragment>
    ),
  )
}

function findQuoteRange(text: string, quote?: string): [number, number] | null {
  const q = quote?.trim()
  if (!q) return null
  const exactIdx = text.toLowerCase().indexOf(q.toLowerCase())
  if (exactIdx !== -1) return [exactIdx, exactIdx + q.length]
  const flexRe = new RegExp(q.split(/\s+/).map(escapeRe).join("\\s+"), "i")
  const m = flexRe.exec(text)
  if (m && m.index !== undefined) return [m.index, m.index + m[0].length]
  return null
}

// The source text a record was read from, with the verbatim quote (prioritized)
// and the record's names marked.
export function Passage({
  text,
  terms,
  quote,
  locator,
}: {
  text?: string
  terms: string[]
  quote?: string
  locator?: string
}) {
  const box = useRef<HTMLDivElement>(null)

  const quoteRange = useMemo(() => (text ? findQuoteRange(text, quote) : null), [text, quote])
  const termsRe = useMemo(() => (terms.length ? new RegExp(`(${terms.map(escapeRe).join("|")})`, "gi") : null), [terms])

  useEffect(() => {
    const target = box.current?.querySelector('mark[data-quote="true"]') ?? box.current?.querySelector("mark")
    target?.scrollIntoView({ block: "nearest" })
  }, [text, terms, quote])

  if (!text) return null

  return (
    <div className="overflow-hidden rounded-md border bg-muted/40">
      {locator && (
        <div className="flex items-center justify-between border-b bg-muted/50 px-2.5 py-1">
          <Badge variant="outline" className="border-slate-200 bg-background font-mono text-[10px] text-slate-700">
            {locator}
          </Badge>
        </div>
      )}
      <div ref={box} className="max-h-72 overflow-auto p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap">
        {quoteRange ? (
          <>
            {highlightTerms(text.slice(0, quoteRange[0]), termsRe, "pre")}
            <mark
              data-quote="true"
              className="rounded-sm bg-emerald-200/75 px-0.5 text-foreground ring-1 ring-emerald-500/40"
            >
              {text.slice(quoteRange[0], quoteRange[1])}
            </mark>
            {highlightTerms(text.slice(quoteRange[1]), termsRe, "post")}
          </>
        ) : (
          highlightTerms(text, termsRe, "all")
        )}
      </div>
    </div>
  )
}
