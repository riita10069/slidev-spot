#!/usr/bin/env node
// slidev-spot の MCP を、AI の client と同じ Streamable HTTP の JSON-RPC で呼ぶ。依存は使わない。
//   node call.mjs <base url> <tool> [JSON の引数]   tool に tools/list を渡すと、tool の名前を並べる
// tool の結果の text を標準出力に書き、tool が誤りを返したら exit 1 にする。

const [base, tool, raw = "{}"] = process.argv.slice(2);
if (base === undefined || tool === undefined) {
  process.stderr.write("usage: call.mjs <base url> <tool> [json]\n");
  process.exit(2);
}
// token は MCP_TOKEN から読む。無ければ MCP_USER の利用者として e2e/token.mjs で取る。
const token = process.env.MCP_TOKEN ?? (process.env.MCP_USER === undefined ? "" : (await import("node:child_process")).execFileSync(process.execPath, [new URL("../e2e/token.mjs", import.meta.url).pathname, base, process.env.MCP_USER], { encoding: "utf8" }).trim());
const args = JSON.parse(raw);

let session;
let id = 0;
async function rpc(method, params) {
  const response = await fetch(`${base.replace(/\/$/, "")}/mcp`, {
    method: "POST",
    headers: {
      "content-type": "application/json",
      accept: "application/json, text/event-stream",
      authorization: `Bearer ${token}`,
      ...(session === undefined ? {} : { "mcp-session-id": session }),
    },
    body: JSON.stringify({ jsonrpc: "2.0", id: ++id, method, params }),
  });
  session = response.headers.get("mcp-session-id") ?? session;
  const text = await response.text();
  if (!response.ok) throw new Error(`${method}: HTTP ${response.status} ${text.slice(0, 300)}`);
  const body = (response.headers.get("content-type") ?? "").includes("text/event-stream")
    ? text.split("\n").filter((l) => l.startsWith("data:")).map((l) => l.slice(5).trim()).filter((l) => l !== "").map((l) => JSON.parse(l)).find((m) => m.id === id)
    : JSON.parse(text);
  if (body?.error !== undefined) throw new Error(`${method}: ${body.error.message}`);
  return body?.result;
}

try {
  await rpc("initialize", { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "formica-playbook", version: "1" } });
  await fetch(`${base.replace(/\/$/, "")}/mcp`, {
    method: "POST",
    headers: { "content-type": "application/json", accept: "application/json, text/event-stream", authorization: `Bearer ${token}`, ...(session === undefined ? {} : { "mcp-session-id": session }) },
    body: JSON.stringify({ jsonrpc: "2.0", method: "notifications/initialized" }),
  });
  const result = tool === "tools/list" ? await rpc("tools/list", {}) : await rpc("tools/call", { name: tool, arguments: args });
  const text = tool === "tools/list" ? result.tools.map((t) => t.name).join("\n") : (result.content ?? []).map((c) => c.text ?? "").join("\n");
  process.stdout.write(`${text}\n`);
  process.exit(result?.isError === true ? 1 : 0);
} catch (error) {
  process.stdout.write(`${error instanceof Error ? error.message : String(error)}\n`);
  process.exit(1);
}
