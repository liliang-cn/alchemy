import "./app.css"

import { StrictMode, useEffect, useState } from "react"
import { createRoot } from "react-dom/client"
import { Toaster } from "sonner"

import { TooltipProvider } from "@/components/ui/tooltip"
import { Unauthorized } from "@/lib/api"
import { Home } from "@/pages/home"
import { JobPage } from "@/pages/job"
import { SignIn } from "@/pages/sign-in"

function route() {
  const m = /^\/ui\/jobs\/([^/]+)\/?$/.exec(location.pathname)
  return m ? { job: decodeURIComponent(m[1]) } : { job: "" }
}

function App() {
  const [signedOut, setSignedOut] = useState(false)
  const [epoch, setEpoch] = useState(0)
  useEffect(() => {
    const onErr = (e: PromiseRejectionEvent) => {
      if (e.reason instanceof Unauthorized) {
        e.preventDefault()
        setSignedOut(true)
      }
    }
    addEventListener("unhandledrejection", onErr)
    return () => removeEventListener("unhandledrejection", onErr)
  }, [])
  if (signedOut) {
    return (
      <SignIn
        onDone={() => {
          setSignedOut(false)
          setEpoch((n) => n + 1)
        }}
      />
    )
  }
  const { job } = route()
  const onAuth = () => setSignedOut(true)
  return job ? <JobPage key={epoch} id={job} onAuth={onAuth} /> : <Home key={epoch} onAuth={onAuth} />
}

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <TooltipProvider delayDuration={200}>
      <App />
      <Toaster position="bottom-right" theme="light" richColors closeButton />
    </TooltipProvider>
  </StrictMode>,
)
