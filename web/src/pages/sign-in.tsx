import { KeyRound } from "lucide-react"
import { useState } from "react"

import { Logo } from "@/components/shell"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { api } from "@/lib/api"

export function SignIn({ onDone }: { onDone: () => void }) {
  const [token, setToken] = useState("")
  const [err, setErr] = useState("")
  const [busy, setBusy] = useState(false)
  return (
    <div className="flex min-h-svh items-center justify-center bg-muted/40 p-6">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle className="flex items-center gap-2 text-lg">
            <Logo className="size-6" />
            alchemy
          </CardTitle>
        </CardHeader>
        <CardContent>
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
              <Label htmlFor="token">Bearer token</Label>
              <Input id="token" type="password" autoComplete="off" autoFocus value={token} onChange={(e) => setToken(e.target.value)} />
            </div>
            {err && <p className="text-sm text-destructive">{err}</p>}
            <Button type="submit" disabled={busy || !token.trim()}>
              <KeyRound />
              Sign in
            </Button>
          </form>
        </CardContent>
      </Card>
    </div>
  )
}
