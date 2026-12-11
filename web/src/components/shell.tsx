import { LogOut, Moon, Sun } from "lucide-react"
import { useEffect, useState, type ReactNode } from "react"

import { Button } from "@/components/ui/button"
import { api } from "@/lib/api"

function initialTheme(): "light" | "dark" {
  return localStorage.getItem("alchemy.theme") === "dark" ? "dark" : "light"
}

export function Shell({
  children,
  leading,
  crumb,
  actions,
  fill,
  onHome,
}: {
  children: ReactNode
  leading?: ReactNode
  crumb?: ReactNode
  actions?: ReactNode
  fill?: boolean
  onHome?: () => void
}) {
  const [theme, setTheme] = useState<"light" | "dark">(initialTheme)

  useEffect(() => {
    const root = document.documentElement
    if (theme === "dark") {
      root.setAttribute("data-theme", "dark")
    } else {
      root.removeAttribute("data-theme")
    }
    localStorage.setItem("alchemy.theme", theme)
  }, [theme])

  return (
    <div className={fill ? "flex min-h-svh flex-col bg-background lg:h-svh lg:overflow-hidden" : "flex min-h-svh flex-col bg-background"}>
      <header className="sticky top-0 z-20 flex h-13 shrink-0 items-center gap-2.5 border-b bg-background/95 px-4 backdrop-blur">
        {leading}
        <a
          href="/ui/"
          onClick={(e) => {
            if (onHome) {
              e.preventDefault()
              onHome()
            }
          }}
          className="flex items-center gap-2 text-[15px] font-semibold tracking-tight text-foreground transition-opacity hover:opacity-80"
        >
          <Logo className="size-5" />
          <span>alchemy</span>
        </a>
        {crumb && <span className="text-muted-foreground/50">/</span>}
        <div className="flex min-w-0 flex-1 items-center gap-2.5">{crumb}</div>
        <div className="flex items-center gap-1.5">
          {actions}
          <Button
            variant="ghost"
            size="icon"
            className="size-8 text-muted-foreground hover:text-foreground"
            onClick={() => setTheme((t) => (t === "dark" ? "light" : "dark"))}
            aria-label={theme === "dark" ? "Light mode" : "Dark mode"}
          >
            {theme === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className="h-8 gap-1.5 px-2.5 text-xs text-muted-foreground hover:text-foreground"
            onClick={async () => {
              await api.signOut()
              location.reload()
            }}
          >
            <LogOut className="size-3.5" />
            Sign out
          </Button>
        </div>
      </header>
      {children}
    </div>
  )
}

export function Logo({ className = "size-5" }: { className?: string }) {
  return (
    <svg viewBox="0 0 18 18" className={className} aria-hidden>
      <circle cx="5.5" cy="9" r="3.4" fill="var(--read)" />
      <circle cx="12.5" cy="9" r="2.8" fill="none" stroke="var(--guess)" strokeWidth="1.8" strokeDasharray="2.2 1.6" />
    </svg>
  )
}
