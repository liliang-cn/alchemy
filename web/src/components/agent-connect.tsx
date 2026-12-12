import { Bot, Check, Copy, Terminal } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"

import { Button } from "@/components/ui/button"
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"

function CodeBlock({ label, code }: { label: string; code: string }) {
  const [copied, setCopied] = useState(false)

  function copy() {
    void navigator.clipboard.writeText(code)
    setCopied(true)
    toast.success("Copied")
    window.setTimeout(() => setCopied(false), 1500)
  }

  return (
    <div className="space-y-1.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] font-medium uppercase tracking-wider text-muted-foreground">{label}</span>
        <Button type="button" variant="ghost" size="sm" className="h-6 gap-1 px-2 text-[11px]" onClick={copy}>
          {copied ? <Check className="size-3 text-emerald-600" /> : <Copy className="size-3" />}
          {copied ? "Copied" : "Copy"}
        </Button>
      </div>
      <pre className="overflow-x-auto rounded-lg border bg-muted/40 p-3 font-mono text-[11px] leading-relaxed text-foreground">
        <code>{code}</code>
      </pre>
    </div>
  )
}

export function AgentConnectDialog({ jobId }: { jobId: string }) {
  const origin = typeof window !== "undefined" ? window.location.origin : "http://127.0.0.1:7432"
  const shortId = jobId.slice(0, 8)
  const jsonFile = `alchemy-${shortId}.json`

  const claudeCmd = `claude mcp add --scope local alchemy -e ALCHEMY_TOKEN_FILE=/path/to/token -- \\\n  alchemy-mcp -alchemy-http ${origin} -job ${jobId}`

  const mcpJson = JSON.stringify(
    {
      mcpServers: {
        alchemy: {
          command: "alchemy-mcp",
          args: ["-alchemy-http", origin, "-job", jobId],
          env: { ALCHEMY_TOKEN_FILE: "/path/to/token" },
        },
      },
    },
    null,
    2,
  )

  const streamableHttpCmd = `ALCHEMY_TOKEN_FILE=/path/to/token alchemy-mcp \\\n  -alchemy-http ${origin} -job ${jobId} -http 127.0.0.1:47320`

  const localMcpCmd = `alchemy-mcp -file ${jsonFile}`

  const cliLiveCmd = `export ALCHEMY_TOKEN_FILE=/path/to/token\nalchemy query -http ${origin} -job ${jobId} types\nalchemy query -http ${origin} -job ${jobId} find "<name>"\nalchemy query -http ${origin} -job ${jobId} claims "<entity-id>"\nalchemy query -http ${origin} -job ${jobId} open-questions`

  const cliForwardCmd = `alchemy query -http ${origin} -job ${jobId} \\\n  -args '{"id":"<entity-id>"}' graph_claims`

  const cliFileCmd = `alchemy query ${jsonFile} types\nalchemy query ${jsonFile} find "<name>"`

  const toolsSchemaCmd = `alchemy tools -format openai      # OpenAI / Ollama / DeepSeek\nalchemy tools -format anthropic   # Claude Messages API`

  const pythonCmd = `ALCHEMY_TOKEN_FILE=/path/to/token python3 examples/python-harness/agent.py \\\n  --http ${origin} --job ${jobId} \\\n  --base-url http://127.0.0.1:11434/v1 --model qwen3.5:9b-mlx \\\n  "What depends on <service>?"`

  return (
    <Dialog>
      <DialogTrigger asChild>
        <Button variant="outline" size="sm" className="h-7 gap-1.5 px-2.5 text-xs">
          <Bot className="size-3.5" />
          Agent
        </Button>
      </DialogTrigger>
      <DialogContent className="max-w-2xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-base">
            <Terminal className="size-4 text-primary" />
            <span>Connect Agent / Harness</span>
            <span className="rounded bg-secondary px-1.5 py-0.5 font-mono text-[11px] font-normal text-muted-foreground">{shortId}</span>
          </DialogTitle>
        </DialogHeader>

        <Tabs defaultValue="mcp" className="mt-1">
          <TabsList className="grid w-full grid-cols-3">
            <TabsTrigger value="mcp">MCP</TabsTrigger>
            <TabsTrigger value="cli">CLI</TabsTrigger>
            <TabsTrigger value="harness">Harness / SDK</TabsTrigger>
          </TabsList>

          <TabsContent value="mcp" className="mt-3 space-y-3">
            <CodeBlock label="Claude Code (stdio)" code={claudeCmd} />
            <CodeBlock label=".mcp.json (Cursor / Antigravity / Codex)" code={mcpJson} />
            <CodeBlock label="Streamable HTTP (LangGraph / OpenAI / CrewAI)" code={streamableHttpCmd} />
            <CodeBlock label="Zero-server local JSON" code={localMcpCmd} />
          </TabsContent>

          <TabsContent value="cli" className="mt-3 space-y-3">
            <CodeBlock label="Query live job" code={cliLiveCmd} />
            <CodeBlock label="Forward LLM tool call" code={cliForwardCmd} />
            <CodeBlock label="Query exported JSON" code={cliFileCmd} />
          </TabsContent>

          <TabsContent value="harness" className="mt-3 space-y-3">
            <CodeBlock label="Export tool schemas & grounding prompt" code={toolsSchemaCmd} />
            <CodeBlock label="Python tool-calling harness" code={pythonCmd} />
          </TabsContent>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
