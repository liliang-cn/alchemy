import { AlertTriangle, Check, Cpu, Loader2 } from "lucide-react"

import { ScrollArea } from "@/components/ui/scroll-area"
import { label, type JobEvent, type JobState } from "@/lib/api"
import { cn } from "@/lib/utils"

const STAGES = ["read", "extract", "verify", "review", "embed"] as const

function fmtTime(iso?: string): string {
  if (!iso) return ""
  const d = new Date(iso)
  return d.toLocaleTimeString([], { hour12: false, hour: "2-digit", minute: "2-digit", second: "2-digit" })
}

export function LiveTimeline({
  events,
  state,
  stage,
  compact = false,
}: {
  events: JobEvent[]
  state?: JobState
  stage?: string
  compact?: boolean
}) {
  const latest = events[events.length - 1]
  const activeStage = (latest?.stage || stage || "").toLowerCase()
  const activeIdx = STAGES.indexOf(activeStage as (typeof STAGES)[number])
  const finished = state === "JOB_STATE_SUCCEEDED" || state === "JOB_STATE_NEEDS_REVIEW"
  const failed = state === "JOB_STATE_FAILED" || state === "JOB_STATE_CANCELLED"

  const callsByStage = latest?.model_calls_by_stage ?? []
  const totalCalls = Number(latest?.model_calls ?? 0) || callsByStage.reduce((s, c) => s + (c.calls ?? 0), 0)
  const totalTokens = callsByStage.reduce((s, c) => s + (c.tokens ?? 0), 0)

  const body = (
    <div className={cn("grid gap-4", compact ? "p-3.5" : "mx-auto w-full max-w-2xl p-6")}>
      {/* Pipeline stage stepper */}
      <div className="grid grid-cols-5 gap-1.5">
        {STAGES.map((st, idx) => {
          const done = finished || (activeIdx >= 0 && idx < activeIdx)
          const current = !finished && !failed && idx === activeIdx
          return (
            <div
              key={st}
              className={cn(
                "flex items-center justify-center gap-1.5 rounded-md border px-2 py-2 text-xs font-medium transition-colors",
                done
                  ? "border-emerald-200 bg-emerald-50 text-emerald-700"
                  : current
                    ? "border-[var(--read)] bg-[var(--read)]/10 text-[var(--read)]"
                    : "border-border bg-card text-muted-foreground",
              )}
            >
              {done ? (
                <Check className="size-3.5 shrink-0" />
              ) : current ? (
                <Loader2 className="size-3.5 shrink-0 animate-spin" />
              ) : (
                <span className="size-1.5 rounded-full bg-current opacity-40" />
              )}
              <span className="truncate">{st}</span>
            </div>
          )
        })}
      </div>

      {/* Live metrics */}
      <div className="grid grid-cols-3 gap-2">
        <div className="rounded-md border bg-card px-3 py-2">
          <div className="text-[10px] font-medium text-muted-foreground uppercase">State</div>
          <div className="mt-0.5 text-sm font-semibold capitalize">{state ? label(state) : "connecting"}</div>
        </div>
        <div className="rounded-md border bg-card px-3 py-2">
          <div className="flex items-center gap-1 text-[10px] font-medium text-muted-foreground uppercase">
            <Cpu className="size-3" />
            Model calls
          </div>
          <div className="mt-0.5 font-mono text-sm font-semibold tabular-nums">{totalCalls}</div>
        </div>
        <div className="rounded-md border bg-card px-3 py-2">
          <div className="text-[10px] font-medium text-muted-foreground uppercase">Tokens</div>
          <div className="mt-0.5 font-mono text-sm font-semibold tabular-nums">{totalTokens.toLocaleString()}</div>
        </div>
      </div>

      {/* Model breakdown if present */}
      {callsByStage.length > 0 && (
        <div className="rounded-md border bg-card">
          <div className="border-b px-3 py-1.5 text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">Spend by stage</div>
          <div className="divide-y">
            {callsByStage.map((c, i) => (
              <div key={`${c.model}-${c.stage}-${i}`} className="flex items-center justify-between px-3 py-1.5 text-xs">
                <div className="flex items-center gap-2">
                  <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px]">{c.stage}</span>
                  <span className="font-mono text-foreground">{c.model}</span>
                </div>
                <span className="font-mono text-muted-foreground tabular-nums">
                  {c.calls} calls{c.tokens ? ` · ${c.tokens.toLocaleString()} tok` : ""}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* Event stream log */}
      <div className="rounded-md border bg-card">
        <div className="flex items-center justify-between border-b px-3 py-1.5">
          <span className="text-[11px] font-semibold tracking-wide text-muted-foreground uppercase">Events ({events.length})</span>
          {!finished && !failed && (
            <span className="inline-flex items-center gap-1 text-[11px] font-medium text-emerald-600">
              <span className="size-1.5 animate-pulse rounded-full bg-emerald-500" />
              Live
            </span>
          )}
        </div>
        <div className="max-h-72 divide-y overflow-y-auto">
          {events.length === 0 ? (
            <div className="px-3 py-6 text-center text-xs text-muted-foreground">No events</div>
          ) : (
            [...events].reverse().map((ev, i) => (
              <div key={i} className="flex items-start gap-2.5 px-3 py-2 text-xs">
                <span className="shrink-0 font-mono text-[10px] text-muted-foreground tabular-nums">{fmtTime(ev.at)}</span>
                {ev.stage && <span className="shrink-0 rounded bg-secondary px-1.5 py-0.5 font-mono text-[10px] text-foreground">{ev.stage}</span>}
                <div className="min-w-0 flex-1">
                  {ev.conflict ? (
                    <div className="flex items-start gap-1.5 text-amber-800">
                      <AlertTriangle className="mt-0.5 size-3.5 shrink-0" />
                      <span className="break-words">{ev.conflict.detail || ev.conflict.subject}</span>
                    </div>
                  ) : (
                    <span className="text-foreground">
                      {ev.message || (ev.state ? label(ev.state) : ev.stage || "update")}
                    </span>
                  )}
                </div>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  )

  if (compact) {
    return <ScrollArea className="min-h-0 flex-1">{body}</ScrollArea>
  }
  return <div className="flex min-h-0 flex-1 items-center justify-center overflow-y-auto">{body}</div>
}
