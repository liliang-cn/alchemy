import { ArrowRight, Check, Copy, Loader2, Sparkles } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { ScrollArea } from "@/components/ui/scroll-area"
import { api, Unauthorized, type ExtendOntologyResult, type Proposal } from "@/lib/api"
import { DEFAULT_ONTOLOGY } from "@/lib/presets"

export function ProposalsPanel({
  proposals,
  onAuth,
  onUseOntology,
}: {
  proposals: Proposal[]
  onAuth: () => void
  onUseOntology?: (nextOntology: string) => void
}) {
  const [selected, setSelected] = useState<Set<number>>(() => new Set(proposals.map((_, i) => i)))
  const [by, setBy] = useState(() => localStorage.getItem("alchemy.reviewer") || "reviewer")
  const [part, setPart] = useState("prose")
  const [busy, setBusy] = useState(false)
  const [promoted, setPromoted] = useState<ExtendOntologyResult | null>(null)
  const [copied, setCopied] = useState(false)

  const toggle = (i: number) => {
    setSelected((prev) => {
      const next = new Set(prev)
      if (next.has(i)) next.delete(i)
      else next.add(i)
      return next
    })
  }

  const promote = async () => {
    const picked = proposals.filter((_, i) => selected.has(i))
    if (!picked.length) return
    setBusy(true)
    localStorage.setItem("alchemy.reviewer", by.trim() || "reviewer")
    try {
      const baseOntology = localStorage.getItem("alchemy.ontology") || DEFAULT_ONTOLOGY
      const res = await api.extendOntology({
        ontology: baseOntology,
        part,
        by: by.trim() || "reviewer",
        proposals: picked,
      })
      setPromoted(res)
      toast.success(`Promoted ${res.added.length} type(s) to ${res.id}`)
    } catch (e) {
      if (e instanceof Unauthorized) return onAuth()
      toast.error((e as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const copyJSON = async () => {
    if (!promoted) return
    await navigator.clipboard.writeText(promoted.ontology)
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }

  return (
    <ScrollArea className="min-h-0 flex-1">
      <div className="grid gap-3.5 p-4">
        <div className="grid gap-1.5">
          {proposals.map((p, i) => (
            <label
              key={`${p.kind}-${p.type}-${i}`}
              className="flex cursor-pointer items-start gap-2.5 rounded-lg border bg-card p-2.5 transition-colors hover:bg-muted/40"
            >
              <Checkbox checked={selected.has(i)} onCheckedChange={() => toggle(i)} className="mt-0.5" />
              <div className="min-w-0 flex-1">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-mono text-xs font-semibold text-foreground">{p.type}</span>
                  <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                    {p.kind} · {p.records}
                  </span>
                </div>
                {p.kind === "relation" && (p.from?.length || p.to?.length) ? (
                  <div className="mt-1 flex items-center gap-1 font-mono text-[11px] text-muted-foreground">
                    <span>{(p.from ?? []).join("|") || "?"}</span>
                    <ArrowRight className="size-3" />
                    <span>{(p.to ?? []).join("|") || "?"}</span>
                  </div>
                ) : null}
              </div>
            </label>
          ))}
        </div>

        <div className="grid grid-cols-2 gap-2">
          <div className="grid gap-1">
            <Label htmlFor="prop-by" className="text-[11px] text-muted-foreground">
              Reviewer
            </Label>
            <Input id="prop-by" value={by} onChange={(e) => setBy(e.target.value)} className="h-8 text-xs" />
          </div>
          <div className="grid gap-1">
            <Label htmlFor="prop-part" className="text-[11px] text-muted-foreground">
              Part
            </Label>
            <Input id="prop-part" value={part} onChange={(e) => setPart(e.target.value)} className="h-8 font-mono text-xs" />
          </div>
        </div>

        <Button type="button" disabled={busy || selected.size === 0} onClick={promote} className="h-8 gap-1.5 text-xs">
          {busy ? <Loader2 className="size-3.5 animate-spin" /> : <Sparkles className="size-3.5" />}
          Promote ({selected.size}) to next ontology version
        </Button>

        {promoted && (
          <div className="grid gap-2.5 rounded-lg border border-emerald-200 bg-emerald-50/50 p-3">
            <div className="flex items-center justify-between">
              <span className="font-mono text-xs font-semibold text-emerald-800">{promoted.id}</span>
              <span className="text-[11px] text-emerald-700">+{promoted.added.join(", ")}</span>
            </div>
            <div className="flex items-center gap-2">
              {onUseOntology && (
                <Button
                  type="button"
                  size="sm"
                  className="h-7 flex-1 text-xs"
                  onClick={() => onUseOntology(promoted.ontology)}
                >
                  Use in New job
                </Button>
              )}
              <Button type="button" variant="outline" size="sm" className="h-7 gap-1 bg-card px-2.5 text-xs" onClick={copyJSON}>
                {copied ? <Check className="size-3" /> : <Copy className="size-3" />}
                {copied ? "Copied" : "Copy"}
              </Button>
            </div>
          </div>
        )}
      </div>
    </ScrollArea>
  )
}
