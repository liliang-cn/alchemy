import { Check, ChevronLeft, ChevronRight, Loader2, Pencil, X } from "lucide-react"
import { useEffect, useMemo, useState } from "react"

import { Passage } from "@/components/passage"
import { PRODUCER_NAME, ProvenanceTable, TemporalBadge } from "@/components/provenance"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Progress } from "@/components/ui/progress"
import { ScrollArea } from "@/components/ui/scroll-area"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import {
  label,
  type Chunk,
  type Conflict,
  type Decision,
  type Edit,
  type Relation,
  type ReviewItem,
  type ReviewKind,
  type ReviewVerb,
} from "@/lib/api"
import { chunkFor, recordOfItem, type GRecord } from "@/lib/graph"
import { cn } from "@/lib/utils"

const KIND_STYLE: Partial<Record<ReviewKind, string>> = {
  REVIEW_KIND_CONFLICT: "border-red-200 bg-red-50 text-red-700",
  REVIEW_KIND_VIOLATION: "border-red-200 bg-red-50 text-red-700",
  REVIEW_KIND_DUPLICATE: "border-violet-200 bg-violet-50 text-violet-700",
  REVIEW_KIND_GUESS: "border-orange-200 bg-orange-50 text-orange-700",
  REVIEW_KIND_LOW_CONFIDENCE: "border-orange-200 bg-orange-50 text-orange-700",
  REVIEW_KIND_UNCHECKED: "border-slate-200 bg-slate-50 text-slate-700",
}

const VERB_STYLE: Partial<Record<ReviewVerb, string>> = {
  REVIEW_VERB_ACCEPT: "text-emerald-700",
  REVIEW_VERB_EDIT: "text-blue-700",
  REVIEW_VERB_ALWAYS: "text-emerald-700",
  REVIEW_VERB_REJECT: "text-red-700",
}

export function KindBadge({ kind }: { kind: ReviewKind }) {
  return (
    <Badge variant="outline" className={cn("text-[11px] capitalize", KIND_STYLE[kind])}>
      {label(kind)}
    </Badge>
  )
}

// One line in the queue: the record in a person's words, not the item id.
function headline(it: ReviewItem, names: Map<string, string>) {
  const r = recordOfItem(it)
  if (r?.kind === "entity") return { title: r.name, sub: r.type }
  if (r?.kind === "relation") return { title: `${names.get(r.from) ?? r.from} → ${names.get(r.to) ?? r.to}`, sub: r.type }
  return { title: it.subject, sub: "" }
}

export function ReviewPanel({
  items,
  current,
  onPick,
  onDecide,
  names,
  terms,
  conflicts,
  chunks = [],
  relations = [],
}: {
  conflicts: Conflict[]
  items: ReviewItem[]
  current: ReviewItem | null
  onPick: (it: ReviewItem) => void
  onDecide: (d: Decision) => Promise<void>
  names: Map<string, string>
  terms: string[]
  chunks?: Chunk[]
  relations?: Relation[]
}) {
  const [filter, setFilter] = useState<"open" | "all">("open")
  const answered = items.filter((i) => i.answer?.verb).length
  const shown = useMemo(() => items.filter((i) => filter === "all" || !i.answer?.verb), [items, filter])
  const idx = current ? items.findIndex((i) => i.id === current.id) : -1

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="grid gap-2 border-b p-4">
        <div className="flex items-baseline justify-between text-sm">
          <span className="font-medium">
            {answered} / {items.length} reviewed
          </span>
          <Tabs value={filter} onValueChange={(v) => setFilter(v as "open" | "all")}>
            <TabsList className="h-7">
              <TabsTrigger value="open" className="px-2 text-xs">
                Open {items.length - answered}
              </TabsTrigger>
              <TabsTrigger value="all" className="px-2 text-xs">
                All {items.length}
              </TabsTrigger>
            </TabsList>
          </Tabs>
        </div>
        <Progress value={items.length ? (answered / items.length) * 100 : 0} className="h-1.5" />
      </div>

      <ScrollArea className="h-44 shrink-0 border-b">
        <ul className="p-1.5">
          {shown.map((it) => {
            const h = headline(it, names)
            return (
              <li key={it.id}>
                <button
                  className={cn(
                    "flex w-full items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-sm hover:bg-muted",
                    current?.id === it.id && "bg-primary/10 hover:bg-primary/10",
                  )}
                  onClick={() => onPick(it)}
                >
                  <span
                    className={cn(
                      "size-2 shrink-0 rounded-full",
                      !it.answer?.verb ? "bg-[var(--guess)]" : it.answer.verb === "REVIEW_VERB_REJECT" ? "bg-red-500" : "bg-[var(--human)]",
                    )}
                  />
                  <span className="min-w-0 flex-1 truncate">{h.title}</span>
                  <span className="shrink-0 font-mono text-[11px] text-muted-foreground">{h.sub}</span>
                </button>
              </li>
            )
          })}
          {!shown.length && <li className="p-6 text-center text-sm text-muted-foreground">All reviewed</li>}
        </ul>
      </ScrollArea>

      <ScrollArea className="min-h-0 flex-1">
        {current ? (
          <ItemDetail
            key={current.id}
            item={current}
            conflict={current.kind === "REVIEW_KIND_CONFLICT" ? conflicts.find((c) => c.subject === current.subject) : undefined}
            chunks={chunks}
            relations={relations}
            names={names}
            terms={terms}
            onDecide={onDecide}
            prev={idx > 0 ? () => onPick(items[idx - 1]) : undefined}
            next={idx >= 0 && idx < items.length - 1 ? () => onPick(items[idx + 1]) : undefined}
          />
        ) : (
          <p className="p-6 text-center text-sm text-muted-foreground">Select an item</p>
        )}
      </ScrollArea>
    </div>
  )
}

function ItemDetail({
  item,
  conflict,
  chunks,
  relations,
  names,
  terms,
  onDecide,
  prev,
  next,
}: {
  item: ReviewItem
  conflict?: Conflict
  chunks: Chunk[]
  relations: Relation[]
  names: Map<string, string>
  terms: string[]
  onDecide: (d: Decision) => Promise<void>
  prev?: () => void
  next?: () => void
}) {
  const rec = recordOfItem(item)
  const chunk = chunkFor(chunks, item.provenance ?? rec?.provenance)
  const rel =
    rec?.kind === "relation"
      ? relations.find(
          (r) =>
            r.from === rec.from &&
            r.to === rec.to &&
            r.type === rec.type &&
            (r.key ?? "") === (rec.key ?? ""),
        )
      : undefined
  const prov = item.provenance ?? rec?.provenance
  const passageText = item.passage || chunk?.text
  const [by, setBy] = useState(localStorage.getItem("alchemy.by") ?? "")
  const [note, setNote] = useState("")
  const [editing, setEditing] = useState(false)
  const [edit, setEdit] = useState<Edit>({})
  const [busy, setBusy] = useState<ReviewVerb | null>(null)
  const h = headline(item, names)

  const send = async (verb: ReviewVerb) => {
    const d: Decision = { item_id: item.id, verb, by: by.trim(), note: note.trim() }
    if (verb === "REVIEW_VERB_EDIT") {
      const changed = Object.fromEntries(Object.entries(edit).filter(([, v]) => v && v.trim()).map(([k, v]) => [k, v!.trim()]))
      d.edit = changed
    }
    localStorage.setItem("alchemy.by", by.trim())
    setBusy(verb)
    try {
      await onDecide(d)
    } finally {
      setBusy(null)
    }
  }

  // a / r / e, and j / k to move: a long queue is reviewed from the keyboard.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (t.closest("input, textarea, [contenteditable]") || e.metaKey || e.ctrlKey || e.altKey) return
      if (e.key === "j" && next) next()
      else if (e.key === "k" && prev) prev()
      else if (!item.answer?.verb && by.trim() && e.key === "a") send("REVIEW_VERB_ACCEPT")
      else if (!item.answer?.verb && by.trim() && e.key === "r") send("REVIEW_VERB_REJECT")
      else if (!item.answer?.verb && rec && e.key === "e") setEditing(true)
    }
    addEventListener("keydown", onKey)
    return () => removeEventListener("keydown", onKey)
  })

  return (
    <div className="grid gap-4 p-4">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="mb-1 flex flex-wrap items-center gap-1.5">
            <KindBadge kind={item.kind} />
            {h.sub && <span className="font-mono text-xs text-muted-foreground">{h.sub}</span>}
            <TemporalBadge validFrom={rel?.valid_from} validTo={rel?.valid_to} />
          </div>
          <h3 className="text-base leading-snug font-semibold break-words">{h.title}</h3>
          <p className="mt-1 text-xs text-muted-foreground">{item.summary}</p>
        </div>
        <div className="flex shrink-0">
          <Button variant="ghost" size="icon" className="size-7" disabled={!prev} onClick={prev} aria-label="Previous">
            <ChevronLeft />
          </Button>
          <Button variant="ghost" size="icon" className="size-7" disabled={!next} onClick={next} aria-label="Next">
            <ChevronRight />
          </Button>
        </div>
      </div>

      {conflict && (
        <div className="grid grid-cols-2 gap-2">
          {[conflict.left, conflict.right].map((c, i) => (
            <div key={i} className="rounded-md border p-2.5 text-sm">
              <p className="font-medium break-words">{c?.statement}</p>
              <p className="mt-1 font-mono text-[11px] text-muted-foreground">
                {c?.provenance?.source}
                {c?.provenance?.producer ? ` · ${PRODUCER_NAME[c.provenance.producer]}` : ""}
              </p>
            </div>
          ))}
        </div>
      )}

      {(passageText || terms.length > 0) && (
        <Passage text={passageText} terms={terms} quote={prov?.quote} locator={chunk?.locator} />
      )}

      <ProvenanceTable p={prov} locator={chunk?.locator} validFrom={rel?.valid_from} validTo={rel?.valid_to} />

      {item.answer?.verb ? (
        <div className="rounded-lg border bg-muted/40 p-3 text-sm">
          <span className={cn("font-semibold capitalize", VERB_STYLE[item.answer.verb])}>{label(item.answer.verb)}</span>
          {item.answer.by && <span className="text-muted-foreground"> · {item.answer.by}</span>}
          {item.answer.note && <p className="mt-1 text-muted-foreground">{item.answer.note}</p>}
        </div>
      ) : (
        <div className="sticky bottom-0 -mx-4 -mb-4 grid gap-3 border-t bg-card/95 p-4 shadow-[0_-6px_12px_-8px_rgb(0_0_0/0.12)] backdrop-blur">
          <div className="grid grid-cols-[1fr_1.4fr] gap-2">
            <div className="grid gap-1.5">
              <Label htmlFor="by" className="text-xs">
                Reviewer
              </Label>
              <Input id="by" value={by} onChange={(e) => setBy(e.target.value)} className="h-8" />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="note" className="text-xs">
                Note
              </Label>
              <Input id="note" value={note} onChange={(e) => setNote(e.target.value)} className="h-8" />
            </div>
          </div>

          {editing && rec && <EditFields rec={rec} edit={edit} setEdit={setEdit} />}

          <div className="flex gap-2">
            {editing ? (
              <>
                <Button size="sm" className="flex-1" disabled={!by.trim() || !!busy} onClick={() => send("REVIEW_VERB_EDIT")}>
                  {busy === "REVIEW_VERB_EDIT" ? <Loader2 className="animate-spin" /> : <Check />}
                  Save edit
                </Button>
                <Button size="sm" variant="ghost" onClick={() => setEditing(false)}>
                  Cancel
                </Button>
              </>
            ) : (
              <>
                <Button
                  size="sm"
                  className="flex-1 bg-emerald-600 text-white hover:bg-emerald-700"
                  disabled={!by.trim() || !!busy}
                  onClick={() => send("REVIEW_VERB_ACCEPT")}
                >
                  {busy === "REVIEW_VERB_ACCEPT" ? <Loader2 className="animate-spin" /> : <Check />}
                  Accept
                  <kbd className="ml-1 rounded bg-white/20 px-1 font-mono text-[10px]">A</kbd>
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  className="flex-1 border-red-200 text-red-700 hover:bg-red-50 hover:text-red-800"
                  disabled={!by.trim() || !!busy}
                  onClick={() => send("REVIEW_VERB_REJECT")}
                >
                  {busy === "REVIEW_VERB_REJECT" ? <Loader2 className="animate-spin" /> : <X />}
                  Reject
                  <kbd className="ml-1 rounded bg-red-100 px-1 font-mono text-[10px]">R</kbd>
                </Button>
                {rec && (
                  <Button size="sm" variant="outline" onClick={() => setEditing(true)} disabled={!!busy}>
                    <Pencil />
                    Edit
                  </Button>
                )}
              </>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

export function EditFields({ rec, edit, setEdit }: { rec: GRecord; edit: Edit; setEdit: (e: Edit) => void }) {
  const fields: [keyof Edit, string, string][] =
    rec.kind === "entity"
      ? [
          ["name", "Name", rec.name],
          ["type", "Type", rec.type],
          ["into", "Same as (entity id)", ""],
        ]
      : [
          ["type", "Type", rec.type],
          ["from", "From", rec.from],
          ["to", "To", rec.to],
        ]
  return (
    <div className="grid gap-2">
      {fields.map(([k, l, placeholder]) => (
        <div key={k} className="grid grid-cols-[96px_1fr] items-center gap-2">
          <Label htmlFor={`edit-${k}`} className="text-xs text-muted-foreground">
            {l}
          </Label>
          <Input
            id={`edit-${k}`}
            className="h-8 font-mono text-xs"
            placeholder={placeholder}
            value={edit[k] ?? ""}
            onChange={(e) => setEdit({ ...edit, [k]: e.target.value })}
          />
        </div>
      ))}
    </div>
  )
}

