import { KeyRound, Loader2 } from "lucide-react"
import { useState } from "react"

import { Logo } from "@/components/shell"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api } from "@/lib/api"

export function SignIn({ onDone }: { onDone: () => void }) {
  const [token, setToken] = useState("")
  const [err, setErr] = useState("")
  const [busy, setBusy] = useState(false)

  return (
    <div
      className="flex min-h-svh items-center justify-center bg-muted/40 p-6"
      style={{
        backgroundImage: "radial-gradient(color-mix(in oklab, var(--border) 80%, transparent) 1px, transparent 1px)",
        backgroundSize: "20px 20px",
      }}
    >
      <div className="w-full max-w-sm rounded-xl border bg-card p-6 shadow-xs">
        <div className="mb-6 flex items-center gap-2.5">
          <Logo className="size-6" />
          <span className="text-lg font-semibold tracking-tight">alchemy</span>
        </div>
        <form
          className="grid gap-4"
          onSubmit={async (e) => {
            e.preventDefault()
            setBusy(true)
            setErr("")
            try {
              await api.signIn(token.trim())
              setToken("")
              onDone()
            } catch (x) {
              setErr((x as Error).message)
            } finally {
              setBusy(false)
            }
          }}
        >
          <div className="grid gap-2">
            <Label htmlFor="token" className="text-xs font-medium text-muted-foreground">
              Bearer token
            </Label>
            <Input
              id="token"
              type="password"
              autoComplete="off"
              autoFocus
              value={token}
              onChange={(e) => setToken(e.target.value)}
              className="h-9 font-mono text-sm"
            />
          </div>
          {err && <p className="text-xs text-destructive">{err}</p>}
          <Button type="submit" disabled={busy || !token.trim()} className="h-9 w-full gap-2">
            {busy ? <Loader2 className="size-4 animate-spin" /> : <KeyRound className="size-4" />}
            Sign in
          </Button>
        </form>
      </div>
    </div>
  )
}
