#!/usr/bin/env python3
"""Minimal zero-dependency Python Agent Harness for Alchemy.

Demonstrates how any Python AI agent or harness connects to Alchemy without
installing a graph database or third-party SDK:
  1. Loads Alchemy's 8 verified tool schemas + grounding prompt via `alchemy tools -format openai`.
  2. Runs an OpenAI-compatible tool-calling loop (Ollama, OpenAI, DeepSeek, OpenRouter).
  3. Executes every tool call via `alchemy query` against either a local JSON graph
     (`--file graph.json`) or a live Alchemy server job (`--http URL --job ID`).

Example:
  python3 examples/python-harness/agent.py \
    --alchemy ./alchemy \
    --file graph.json \
    --base-url http://127.0.0.1:11434/v1 \
    --model qwen3.5:9b-mlx \
    "Which services run on k3s-eu-west-1 and who owns them?"
"""

from __future__ import annotations

import argparse
import json
import os
import subprocess
import sys
import urllib.error
import urllib.request
from typing import Any


def load_tool_kit(alchemy_bin: str) -> dict[str, Any]:
    out = subprocess.check_output([alchemy_bin, "tools", "-format", "openai"], text=True)
    return json.loads(out)


def call_alchemy_tool(
    alchemy_bin: str,
    tool_name: str,
    arguments_json: str,
    *,
    file_path: str = "",
    http_url: str = "",
    job_id: str = "",
    token_file: str = "",
) -> str:
    cmd = [alchemy_bin, "query"]
    if file_path:
        cmd += ["-file", file_path]
    else:
        cmd += ["-http", http_url, "-job", job_id]
        if token_file:
            cmd += ["-token-file", token_file]
    cmd += ["-args", arguments_json or "{}", tool_name]

    proc = subprocess.run(cmd, capture_output=True, text=True)
    if proc.returncode != 0:
        return f"tool error: {proc.stderr.strip() or proc.stdout.strip()}"
    return proc.stdout.strip()


def chat_completion(
    base_url: str,
    api_key: str,
    model: str,
    messages: list[dict[str, Any]],
    tools: list[dict[str, Any]],
) -> dict[str, Any]:
    url = base_url.rstrip("/") + "/chat/completions"
    payload = json.dumps(
        {
            "model": model,
            "temperature": 0,
            "messages": messages,
            "tools": tools,
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        url,
        data=payload,
        headers={
            "Content-Type": "application/json",
            "Authorization": f"Bearer {api_key}",
        },
        method="POST",
    )
    try:
        with urllib.request.urlopen(req, timeout=180) as resp:
            return json.loads(resp.read().decode("utf-8"))
    except urllib.error.HTTPError as exc:
        body = exc.read().decode("utf-8", errors="replace")
        raise RuntimeError(f"LLM HTTP {exc.code}: {body}") from exc


def main() -> int:
    p = argparse.ArgumentParser(description="Zero-dependency Python Agent Harness over Alchemy")
    p.add_argument("question", help="Question to answer strictly from the knowledge graph")
    p.add_argument("--alchemy", default="alchemy", help="Path to alchemy binary")
    p.add_argument("--file", default="", help="Local alchemy.Result JSON file")
    p.add_argument("--http", default=os.getenv("ALCHEMY_HTTP", ""), help="Live Alchemy HTTP URL")
    p.add_argument("--job", default="", help="Finished job ID on --http server")
    p.add_argument("--token-file", default=os.getenv("ALCHEMY_TOKEN_FILE", ""), help="Bearer token file")
    p.add_argument("--base-url", default=os.getenv("OPENAI_BASE_URL", "http://127.0.0.1:11434/v1"))
    p.add_argument("--model", default=os.getenv("OPENAI_MODEL", "qwen3.5:9b-mlx"))
    p.add_argument("--api-key", default=os.getenv("OPENAI_API_KEY", "ollama"))
    p.add_argument("--max-steps", type=int, default=12)
    args = p.parse_args()

    if not args.file and not args.job:
        p.error("pass either --file <graph.json> or --http <url> --job <id>")

    kit = load_tool_kit(args.alchemy)
    messages: list[dict[str, Any]] = [
        {"role": "system", "content": kit["system_prompt"]},
        {"role": "user", "content": args.question},
    ]

    for step in range(1, args.max_steps + 1):
        resp = chat_completion(args.base_url, args.api_key, args.model, messages, kit["tools"])
        msg = resp["choices"][0]["message"]
        messages.append(msg)

        tool_calls = msg.get("tool_calls") or []
        if not tool_calls:
            print(msg.get("content", "").strip())
            return 0

        for tc in tool_calls:
            fn = tc["function"]
            name = fn["name"]
            raw_args = fn.get("arguments") or "{}"
            print(f"[step {step}] {name}({raw_args})", file=sys.stderr)
            result = call_alchemy_tool(
                args.alchemy,
                name,
                raw_args,
                file_path=args.file,
                http_url=args.http,
                job_id=args.job,
                token_file=args.token_file,
            )
            messages.append(
                {
                    "role": "tool",
                    "tool_call_id": tc["id"],
                    "content": result,
                }
            )

    print("Reached max steps without a final answer.", file=sys.stderr)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
