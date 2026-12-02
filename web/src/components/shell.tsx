import { LogOut } from "lucide-react"
import type { ReactNode } from "react"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"

export function Shell({ children, crumb, actions, fill }: { children: ReactNode; crumb?: ReactNode; actions?: ReactNode; fill?: boolean }) {
  return (
    <div className={fill ? "flex min-h-svh flex-col lg:h-svh lg:overflow-hidden" : "flex min-h-svh flex-col"}>
      <header className="sticky top-0 z-20 flex h-14 shrink-0 items-center gap-3 border-b bg-card/90 px-5 backdrop-blur">
        <a href="/ui/" className="flex items-center gap-2 font-semibold tracking-tight">
          <Logo />
          alchemy
        </a>
        {crumb && <span className="text-muted-foreground">/</span>}
        <div className="flex min-w-0 flex-1 items-center gap-2">{crumb}</div>
        {actions}
        <Button
          variant="ghost"
          size="sm"
          onClick={async () => {
            await api.signOut()
            location.reload()
          }}
        >
          <LogOut />
          Sign out
        </Button>
      </header>
      {children}
    </div>
  )
}

export function Logo({ className = "size-5" }: { className?: string }) {
  return (
    <svg viewBox="0 0 16 16" className={className} aria-hidden>
      <circle cx="5" cy="8" r="3.2" fill="var(--read)" />
      <circle cx="11.5" cy="8" r="2.6" fill="none" stroke="var(--guess)" strokeWidth="1.6" strokeDasharray="2 1.6" />
    </svg>
  )
}
