import { Fragment, useEffect, useRef } from "react"

const escapeRe = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")

// The source text a record was read from, with the record's names marked.
export function Passage({ text, terms }: { text?: string; terms: string[] }) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => {
    box.current?.querySelector("mark")?.scrollIntoView({ block: "nearest" })
  }, [text, terms])
  if (!text) return null
  const re = terms.length ? new RegExp(`(${terms.map(escapeRe).join("|")})`, "gi") : null
  const parts = re ? text.split(re) : [text]
  return (
    <div ref={box} className="max-h-72 overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap">
      {parts.map((p, i) =>
        re && i % 2 === 1 ? (
          <mark key={i} className="rounded-sm bg-amber-200/80 px-0.5 text-foreground">
            {p}
          </mark>
        ) : (
          <Fragment key={i}>{p}</Fragment>
        ),
      )}
    </div>
  )
}
