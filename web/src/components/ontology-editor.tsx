import { AlertCircle, ArrowRight, Check, Code2, Layers, Plus, Trash2 } from "lucide-react"
import { useMemo, useState } from "react"

import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { ONTOLOGY_PRESETS, type OntologyDoc, type OntologyEntity, type OntologyRelation } from "@/lib/presets"
import { cn } from "@/lib/utils"

interface Props {
  value: string
  part: string
  onChange: (next: string) => void
}

function parseOntology(raw: string): { doc: OntologyDoc | null; error: string } {
  if (!raw.trim()) return { doc: null, error: "" }
  try {
    const parsed = JSON.parse(raw) as OntologyDoc
    if (!parsed || typeof parsed !== "object" || !parsed.parts || typeof parsed.parts !== "object") {
      return { doc: null, error: "Missing id or parts object" }
    }
    return { doc: parsed, error: "" }
  } catch (e) {
    return { doc: null, error: (e as Error).message }
  }
}

function splitCSV(s: string): string[] | undefined {
  const items = s
    .split(",")
    .map((x) => x.trim())
    .filter(Boolean)
  return items.length ? items : undefined
}

export function OntologyEditor({ value, part, onChange }: Props) {
  const [mode, setMode] = useState<"visual" | "json">("visual")
  const activePart = part || "prose"

  const { doc, error } = useMemo(() => parseOntology(value), [value])
  const vocab = doc?.parts?.[activePart] ?? doc?.parts?.prose ?? Object.values(doc?.parts ?? {})[0]
  const resolvedPart = doc?.parts?.[activePart] ? activePart : doc?.parts?.prose ? "prose" : Object.keys(doc?.parts ?? {})[0] || activePart

  const emit = (next: OntologyDoc) => onChange(JSON.stringify(next, null, 2))

  const ensureDoc = (): OntologyDoc => {
    if (doc) {
      return {
        id: doc.id || "my-ontology@1",
        parts: {
          ...doc.parts,
          [resolvedPart]: doc.parts[resolvedPart] ?? { entities: [], relations: [] },
        },
      }
    }
    return { id: "my-ontology@1", parts: { [activePart]: { entities: [], relations: [] } } }
  }

  const updateEntities = (fn: (list: OntologyEntity[]) => OntologyEntity[]) => {
    const d = ensureDoc()
    const v = d.parts[resolvedPart] ?? { entities: [], relations: [] }
    d.parts[resolvedPart] = { ...v, entities: fn([...(v.entities ?? [])]) }
    emit(d)
  }

  const updateRelations = (fn: (list: OntologyRelation[]) => OntologyRelation[]) => {
    const d = ensureDoc()
    const v = d.parts[resolvedPart] ?? { entities: [], relations: [] }
    d.parts[resolvedPart] = { ...v, relations: fn([...(v.relations ?? [])]) }
    emit(d)
  }

  const applyPreset = (presetDoc: OntologyDoc) => {
    const firstVocab = Object.values(presetDoc.parts)[0]
    emit({
      id: presetDoc.id,
      parts: { [activePart]: structuredClone(firstVocab) },
    })
  }

  const entityNames = (vocab?.entities ?? []).map((e) => e.name).filter(Boolean)

  return (
    <div className="rounded-lg border bg-card">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b px-3.5 py-2.5">
        <div className="flex items-center gap-2">
          <Label className="text-xs font-semibold tracking-wide text-foreground uppercase">Ontology</Label>
          <div className="flex items-center gap-1">
            {ONTOLOGY_PRESETS.map((p) => (
              <button
                key={p.key}
                type="button"
                onClick={() => applyPreset(p.doc)}
                className={cn(
                  "rounded-md border px-2 py-0.5 text-[11px] font-medium transition-colors",
                  doc?.id === p.doc.id
                    ? "border-foreground/20 bg-foreground text-background"
                    : "border-border bg-background text-muted-foreground hover:bg-muted hover:text-foreground",
                )}
              >
                {p.label}
              </button>
            ))}
          </div>
        </div>

        <div className="flex items-center gap-2">
          {value.trim() && (
            <span className={cn("inline-flex items-center gap-1 text-[11px] font-medium", error ? "text-destructive" : "text-emerald-600")}>
              {error ? <AlertCircle className="size-3" /> : <Check className="size-3" />}
              {error ? "Invalid JSON" : "Valid"}
            </span>
          )}
          <div className="inline-flex rounded-md border bg-muted/50 p-0.5">
            <button
              type="button"
              onClick={() => setMode("visual")}
              disabled={!!error}
              className={cn(
                "inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-colors disabled:opacity-40",
                mode === "visual" ? "bg-background text-foreground shadow-2xs" : "text-muted-foreground hover:text-foreground",
              )}
            >
              <Layers className="size-3" />
              Visual
            </button>
            <button
              type="button"
              onClick={() => setMode("json")}
              className={cn(
                "inline-flex items-center gap-1 rounded px-2 py-0.5 text-[11px] font-medium transition-colors",
                mode === "json" ? "bg-background text-foreground shadow-2xs" : "text-muted-foreground hover:text-foreground",
              )}
            >
              <Code2 className="size-3" />
              JSON
            </button>
          </div>
        </div>
      </div>

      {mode === "visual" && !error ? (
        <div className="grid gap-4 p-3.5">
          <div className="flex items-center gap-3">
            <Label htmlFor="onto-id" className="w-16 shrink-0 text-xs text-muted-foreground">
              ID
            </Label>
            <Input
              id="onto-id"
              value={doc?.id ?? ""}
              placeholder="domain@1"
              onChange={(e) => {
                const d = ensureDoc()
                d.id = e.target.value
                emit(d)
              }}
              className="h-8 max-w-xs font-mono text-xs"
            />
            <span className="rounded bg-muted px-2 py-0.5 font-mono text-[11px] text-muted-foreground">part: {resolvedPart}</span>
          </div>

          <div className="grid gap-4 2xl:grid-cols-2">
            {/* Entities */}
            <div className="grid content-start gap-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-muted-foreground">
                  Entities <span className="ml-1 font-mono text-[11px]">({vocab?.entities?.length ?? 0})</span>
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-6 gap-1 px-2 text-[11px]"
                  onClick={() => updateEntities((list) => [...list, { name: "" }])}
                >
                  <Plus className="size-3" />
                  Entity
                </Button>
              </div>
              <div className="grid gap-1.5">
                {(vocab?.entities ?? []).map((ent, idx) => {
                  const selfLower = ent.name.trim().toLowerCase()
                  const currentSupers = ent.supers ?? []
                  const parentCandidates = [
                    ...new Set([
                      ...entityNames.filter((n) => n.trim().toLowerCase() !== selfLower),
                      ...currentSupers.filter((n) => n.trim().toLowerCase() !== selfLower),
                    ]),
                  ]
                  const toggleSuper = (parent: string) =>
                    updateEntities((list) => {
                      const prev = list[idx].supers ?? []
                      const has = prev.some((s) => s.toLowerCase() === parent.toLowerCase())
                      const nextSupers = has
                        ? prev.filter((s) => s.toLowerCase() !== parent.toLowerCase())
                        : [...prev, parent]
                      const next: OntologyEntity = { ...list[idx] }
                      if (nextSupers.length) next.supers = nextSupers
                      else delete next.supers
                      list[idx] = next
                      return list
                    })

                  return (
                    <div key={idx} className="grid gap-1.5 rounded-md border bg-muted/25 p-1.5">
                      <div className="grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,1fr)_auto] items-center gap-1.5">
                        <Input
                          value={ent.name}
                          placeholder="Type name"
                          onChange={(e) =>
                            updateEntities((list) => {
                              list[idx] = { ...list[idx], name: e.target.value }
                              return list
                            })
                          }
                          className="h-7 bg-background text-xs font-medium"
                        />
                        <Input
                          value={(ent.attributes ?? []).join(", ")}
                          placeholder="attributes"
                          onChange={(e) =>
                            updateEntities((list) => {
                              const next = { ...list[idx], attributes: splitCSV(e.target.value) }
                              if (!next.attributes) delete next.attributes
                              list[idx] = next
                              return list
                            })
                          }
                          className="h-7 bg-background text-xs"
                        />
                        <Input
                          value={(ent.examples ?? []).join(", ")}
                          placeholder="examples"
                          onChange={(e) =>
                            updateEntities((list) => {
                              const next = { ...list[idx], examples: splitCSV(e.target.value) }
                              if (!next.examples) delete next.examples
                              list[idx] = next
                              return list
                            })
                          }
                          className="h-7 bg-background text-xs"
                        />
                        <button
                          type="button"
                          onClick={() => updateEntities((list) => list.filter((_, i) => i !== idx))}
                          className="flex size-7 items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                          aria-label="Remove entity"
                        >
                          <Trash2 className="size-3.5" />
                        </button>
                      </div>
                      {parentCandidates.length > 0 && (
                        <div className="flex flex-wrap items-center gap-1 px-0.5">
                          <span className="mr-0.5 font-mono text-[10px] text-muted-foreground">extends</span>
                          {parentCandidates.map((parent) => {
                            const active = currentSupers.some((s) => s.toLowerCase() === parent.toLowerCase())
                            return (
                              <button
                                key={parent}
                                type="button"
                                onClick={() => toggleSuper(parent)}
                                className={cn(
                                  "rounded border px-1.5 py-0.5 font-mono text-[10px] transition-colors",
                                  active
                                    ? "border-foreground bg-foreground text-background"
                                    : "border-border bg-background text-muted-foreground hover:border-foreground/40 hover:text-foreground",
                                )}
                              >
                                {parent}
                              </button>
                            )
                          })}
                        </div>
                      )}
                    </div>
                  )
                })}
              </div>
            </div>

            {/* Relations */}
            <div className="grid content-start gap-2">
              <div className="flex items-center justify-between">
                <span className="text-xs font-medium text-muted-foreground">
                  Relations <span className="ml-1 font-mono text-[11px]">({vocab?.relations?.length ?? 0})</span>
                </span>
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="h-6 gap-1 px-2 text-[11px]"
                  onClick={() =>
                    updateRelations((list) => [
                      ...list,
                      {
                        name: "",
                        from: entityNames[0] ? [entityNames[0]] : undefined,
                        to: entityNames[1] ? [entityNames[1]] : entityNames[0] ? [entityNames[0]] : undefined,
                      },
                    ])
                  }
                >
                  <Plus className="size-3" />
                  Relation
                </Button>
              </div>
              <div className="grid gap-1.5">
                {(vocab?.relations ?? []).map((rel, idx) => (
                  <div key={idx} className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1.2fr)_auto_minmax(0,1fr)_auto_auto] items-center gap-1 rounded-md border bg-muted/25 p-1.5">
                    <Input
                      value={(rel.from ?? []).join(", ")}
                      placeholder="From"
                      list="alchemy-entity-names"
                      onChange={(e) =>
                        updateRelations((list) => {
                          const next = { ...list[idx], from: splitCSV(e.target.value) }
                          if (!next.from) delete next.from
                          list[idx] = next
                          return list
                        })
                      }
                      className="h-7 bg-background text-xs"
                    />
                    <ArrowRight className="size-3 shrink-0 text-muted-foreground" />
                    <Input
                      value={rel.name}
                      placeholder="RELATION"
                      onChange={(e) =>
                        updateRelations((list) => {
                          list[idx] = { ...list[idx], name: e.target.value }
                          return list
                        })
                      }
                      className="h-7 bg-background font-mono text-xs font-medium"
                    />
                    <ArrowRight className="size-3 shrink-0 text-muted-foreground" />
                    <Input
                      value={(rel.to ?? []).join(", ")}
                      placeholder="To"
                      list="alchemy-entity-names"
                      onChange={(e) =>
                        updateRelations((list) => {
                          const next = { ...list[idx], to: splitCSV(e.target.value) }
                          if (!next.to) delete next.to
                          list[idx] = next
                          return list
                        })
                      }
                      className="h-7 bg-background text-xs"
                    />
                    <button
                      type="button"
                      title="Both ways"
                      onClick={() =>
                        updateRelations((list) => {
                          const next: OntologyRelation = { ...list[idx], both_ways: !list[idx].both_ways }
                          if (!next.both_ways) delete next.both_ways
                          list[idx] = next
                          return list
                        })
                      }
                      className={cn(
                        "h-7 rounded border px-1.5 font-mono text-[11px] transition-colors",
                        rel.both_ways ? "border-foreground bg-foreground text-background" : "border-border bg-background text-muted-foreground hover:text-foreground",
                      )}
                    >
                      ⇄
                    </button>
                    <button
                      type="button"
                      onClick={() => updateRelations((list) => list.filter((_, i) => i !== idx))}
                      className="flex size-7 items-center justify-center rounded text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                      aria-label="Remove relation"
                    >
                      <Trash2 className="size-3.5" />
                    </button>
                  </div>
                ))}
              </div>
              <datalist id="alchemy-entity-names">
                {entityNames.map((n) => (
                  <option key={n} value={n} />
                ))}
              </datalist>
            </div>
          </div>
        </div>
      ) : (
        <div className="p-3.5">
          <Textarea
            spellCheck={false}
            value={value}
            onChange={(e) => onChange(e.target.value)}
            className="h-64 font-mono text-xs leading-relaxed"
          />
          {error && <p className="mt-2 text-xs text-destructive">{error}</p>}
        </div>
      )}
    </div>
  )
}
