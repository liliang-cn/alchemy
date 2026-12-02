import { Loader2 } from "lucide-react"

import { Badge } from "@/components/ui/badge"
import { label, type JobState } from "@/lib/api"
import { cn } from "@/lib/utils"

const STYLE: Partial<Record<JobState, string>> = {
  JOB_STATE_SUCCEEDED: "border-emerald-200 bg-emerald-50 text-emerald-700",
  JOB_STATE_NEEDS_REVIEW: "border-amber-200 bg-amber-50 text-amber-800",
  JOB_STATE_RUNNING: "border-blue-200 bg-blue-50 text-blue-700",
  JOB_STATE_PENDING: "border-blue-200 bg-blue-50 text-blue-700",
  JOB_STATE_FAILED: "border-red-200 bg-red-50 text-red-700",
  JOB_STATE_EXPIRED: "border-slate-200 bg-slate-50 text-slate-600",
  JOB_STATE_CANCELLED: "border-slate-200 bg-slate-50 text-slate-600",
}

export function StateBadge({ state, stage }: { state: JobState; stage?: string }) {
  const busy = state === "JOB_STATE_RUNNING" || state === "JOB_STATE_PENDING"
  return (
    <Badge variant="outline" className={cn("gap-1 capitalize", STYLE[state])}>
      {busy && <Loader2 className="size-3 animate-spin" />}
      {label(state)}
      {busy && stage ? <span className="font-normal opacity-75">· {stage}</span> : null}
    </Badge>
  )
}
