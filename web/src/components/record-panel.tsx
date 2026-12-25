import { Loader2, Pencil, Plus } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"

import { Passage } from "@/components/passage"
import { ProducerBadge, ProvenanceTable, TemporalBadge } from "@/components/provenance"
import { EditFields } from "@/components/review-panel"
import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Separator } from "@/components/ui/separator"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { api, Unauthorized, type Edit, type Entity, type Relation, type Result } from "@/lib/api"
import type { GEdge, GNode, GRecord } from "@/lib/graph"

function Signature({ by, setBy, note, setNote }: { by: string; setBy: (s: string) => void; note: string; setNote: (s: string) => void }) {
  return (
    <div className="grid grid-cols-[1fr_1.4fr] gap-2">
      <div className="grid gap-1.5">
        <Label className="text-xs">Stated by</Label>
        <Input value={by} onChange={(e) => setBy(e.target.value)} className="h-8" />
      </div>
      <div className="grid gap-1.5">
        <Label className="text-xs">Note</Label>
        <Input value={note} onChange={(e) => setNote(e.target.value)} className="h-8" />
      </div>
    </div>
  )
}

// What the assertion came back with: its violations, and the proposals — one
// per type the ontology does not declare.
function outcome(res: Result) {
  const violations = res.violations ?? []
  const proposals = res.proposals ?? []
  if (!violations.length && !proposals.length) return toast.success("Stated")
  toast.warning("Stated, with findings", {
    description: [
      ...violations.map((v) => v.detail),
      ...proposals.map((p) => `undeclared ${p.kind.replace(/^PROPOSAL_KIND_/, "").toLowerCase()} type ${p.type}`),
    ].join("\n"),
  })
}

export function RecordPanel({
  rec,
  node,
  edge,
  passage,
  locator,
  terms,
  names,
  onAuth,
}: {
  rec: GRecord
  node?: GNode
  edge?: GEdge
  passage?: string
  locator?: string
  terms: string[]
  names: Map<string, string>
  onAuth: () => void
}) {
  const attrs = node?.entity?.attributes ?? edge?.relation?.attributes
  const aliases = node?.entity?.aliases ?? []
  const validFrom = edge?.relation?.valid_from
  const validTo = edge?.relation?.valid_to
  return (
    <div className="grid gap-4 p-4">
      <div>
        <div className="mb-1 flex flex-wrap items-center gap-1.5">
          <ProducerBadge p={rec.provenance?.producer} />
          <span className="font-mono text-xs text-muted-foreground">{rec.type}</span>
          <TemporalBadge validFrom={validFrom} validTo={validTo} />
        </div>
        {rec.kind === "entity" ? (
          <h3 className="text-base font-semibold break-words">{rec.name}</h3>
        ) : (
          <h3 className="text-base font-semibold break-words">
            {names.get(rec.from) ?? rec.from} <span className="text-muted-foreground">→</span> {names.get(rec.to) ?? rec.to}
          </h3>
        )}
        <p className="mt-0.5 font-mono text-[11px] break-all text-muted-foreground">{rec.identity}</p>
      </div>

      {aliases.length > 0 && (
        <div className="text-xs">
          <span className="text-muted-foreground">aliases </span>
          {aliases.join(", ")}
        </div>
      )}
      {attrs && Object.keys(attrs).length > 0 && <Attributes attrs={attrs} />}

      <Passage text={passage} terms={terms} quote={rec.provenance?.quote} locator={locator} />
      <ProvenanceTable p={rec.provenance} locator={locator} validFrom={validFrom} validTo={validTo} />
      <Separator />
      <CorrectDialog rec={rec} onAuth={onAuth} />
    </div>
  )
}

// A delivered record is never edited in place: a person states the corrected
// record, and that statement retires the old one.
function CorrectDialog({ rec, onAuth }: { rec: GRecord; onAuth: () => void }) {
  const [open, setOpen] = useState(false)
  const [edit, setEdit] = useState<Edit>({})
  const [by, setBy] = useState(localStorage.getItem("alchemy.by") ?? "")
  const [note, setNote] = useState("")
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    const v = (k: keyof Edit, d: string) => edit[k]?.trim() || d
    const body =
      rec.kind === "entity"
        ? { entities: [{ id: v("into", rec.id), type: v("type", rec.type), name: v("name", rec.name) } as Entity] }
        : { relations: [{ from: v("from", rec.from), to: v("to", rec.to), type: v("type", rec.type), key: rec.key } as Relation] }
    setBusy(true)
    try {
      localStorage.setItem("alchemy.by", by.trim())
      outcome(await api.assert({ ...body, by: by.trim(), note: note.trim(), supersedes: [{ retires: rec.identity, reason: note.trim() }] }))
      setOpen(false)
    } catch (x) {
      if (x instanceof Unauthorized) return onAuth()
      toast.error((x as Error).message)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <Pencil />
          Correct
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Correct {rec.kind}</DialogTitle>
        </DialogHeader>
        <p className="font-mono text-xs break-all text-muted-foreground">retires {rec.identity}</p>
        <EditFields rec={rec} edit={edit} setEdit={setEdit} />
        <Signature by={by} setBy={setBy} note={note} setNote={setNote} />
        <DialogFooter>
          <Button onClick={submit} disabled={busy || !by.trim()}>
            {busy && <Loader2 className="animate-spin" />}
            State correction
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

// A fact no document states, signed by the person who states it.
export function AssertDialog({ onAuth }: { onAuth: () => void }) {
  const [open, setOpen] = useState(false)
  const [kind, setKind] = useState<"entity" | "relation">("entity")
  const [f, setF] = useState({ id: "", type: "", name: "", from: "", to: "", key: "" })
  const [by, setBy] = useState(localStorage.getItem("alchemy.by") ?? "")
  const [note, setNote] = useState("")
  const [busy, setBusy] = useState(false)
  const ok = by.trim() && (kind === "entity" ? f.id.trim() && f.type.trim() : f.from.trim() && f.to.trim() && f.type.trim())

  const submit = async () => {
    setBusy(true)
    try {
      localStorage.setItem("alchemy.by", by.trim())
      const body =
        kind === "entity"
          ? { entities: [{ id: f.id.trim(), type: f.type.trim(), name: f.name.trim() } as Entity] }
          : { relations: [{ from: f.from.trim(), to: f.to.trim(), type: f.type.trim(), key: f.key.trim() } as Relation] }
      outcome(await api.assert({ ...body, by: by.trim(), note: note.trim() }))
      setOpen(false)
    } catch (x) {
      if (x instanceof Unauthorized) return onAuth()
      toast.error((x as Error).message)
    } finally {
      setBusy(false)
    }
  }

  const field = (k: keyof typeof f, l: string) => (
    <div className="grid grid-cols-[72px_1fr] items-center gap-2">
      <Label className="text-xs text-muted-foreground">{l}</Label>
      <Input className="h-8 font-mono text-xs" value={f[k]} onChange={(e) => setF({ ...f, [k]: e.target.value })} />
    </div>
  )

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm">
          <Plus />
          Assert
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Assert a fact</DialogTitle>
        </DialogHeader>
        <Tabs value={kind} onValueChange={(v) => setKind(v as "entity" | "relation")}>
          <TabsList>
            <TabsTrigger value="entity">Entity</TabsTrigger>
            <TabsTrigger value="relation">Relation</TabsTrigger>
          </TabsList>
        </Tabs>
        <div className="grid gap-2">
          {kind === "entity" ? (
            <>
              {field("id", "Id")}
              {field("type", "Type")}
              {field("name", "Name")}
            </>
          ) : (
            <>
              {field("from", "From")}
              {field("type", "Type")}
              {field("to", "To")}
              {field("key", "Key")}
            </>
          )}
        </div>
        <Signature by={by} setBy={setBy} note={note} setNote={setNote} />
        <DialogFooter>
          <Button onClick={submit} disabled={busy || !ok}>
            {busy && <Loader2 className="animate-spin" />}
            Assert
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

const isObj = (v: unknown): v is { [k: string]: unknown } => !!v && typeof v === "object" && !Array.isArray(v)

const scalar = (v: unknown) =>
  v === true ? "✓" : v === false ? "" : Array.isArray(v) ? v.join(", ") : isObj(v) ? JSON.stringify(v) : String(v ?? "")

// Attributes as a list; an attribute that is a map of maps (a table's
// columns) as a small table of its own.
function Attributes({ attrs }: { attrs: { [k: string]: unknown } }) {
  const flat = Object.entries(attrs).filter(([, v]) => !(isObj(v) && Object.values(v).every(isObj)))
  const nested = Object.entries(attrs).filter(([, v]) => isObj(v) && Object.values(v).every(isObj)) as [string, { [k: string]: { [k: string]: unknown } }][]
  return (
    <div className="grid gap-3">
      {flat.length > 0 && (
        <dl className="grid grid-cols-[96px_minmax(0,1fr)] gap-x-3 gap-y-1.5 rounded-md border p-3 text-xs">
          {flat.map(([k, v]) => (
            <div key={k} className="contents">
              <dt className="text-muted-foreground">{k}</dt>
              <dd className="break-words">{scalar(v)}</dd>
            </div>
          ))}
        </dl>
      )}
      {nested.map(([k, rows]) => {
        const cols = [...new Set(Object.values(rows).flatMap((r) => Object.keys(r)))]
        return (
          <div key={k} className="overflow-x-auto rounded-md border">
            <table className="w-full text-xs">
              <thead className="bg-muted/50 text-muted-foreground">
                <tr>
                  <th className="px-2.5 py-1.5 text-left font-medium">{k}</th>
                  {cols.map((c) => (
                    <th key={c} className="px-2.5 py-1.5 text-left font-medium">
                      {c.replace(/_/g, " ")}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {Object.entries(rows).map(([name, r]) => (
                  <tr key={name} className="border-t">
                    <td className="px-2.5 py-1.5 font-mono font-medium">{name}</td>
                    {cols.map((c) => (
                      <td key={c} className="px-2.5 py-1.5 font-mono">
                        {scalar(r[c])}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )
      })}
    </div>
  )
}
