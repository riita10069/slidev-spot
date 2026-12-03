// One request to the server's API with the token, shared by publish and
// search: the answer's status and its JSON body, or the unreachable error.

import { CliError } from "./output.js";
import type { Translate } from "./i18n.js";

export interface Server {
  url: string;
  token: string;
}

export interface Answer {
  status: number;
  // The parsed JSON, or undefined when the body is not JSON.
  body: unknown;
}

export function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === "object" && v !== null && !Array.isArray(v);
}

// What a failed fetch says about the network, without its message: that may
// hold the URL or a header. Only an error code such as ECONNREFUSED is kept.
function networkReason(err: unknown): string {
  const cause = (err as { cause?: unknown } | null)?.cause;
  const nested = (cause as { errors?: unknown[] } | null)?.errors?.[0];
  for (const e of [cause, nested, err]) {
    const code = (e as { code?: unknown } | null)?.code;
    if (typeof code === "string" && /^[A-Z][A-Z0-9_]{0,63}$/.test(code)) return code;
  }
  return "fetch failed";
}

// call sends init to endpoint (an address under server.url) with the token
// as a Bearer header.
export async function call(server: Server, endpoint: URL, init: { method: string; body?: FormData }, t: Translate): Promise<Answer> {
  let status: number;
  let text: string;
  try {
    const res = await fetch(endpoint, {
      ...init,
      headers: { Authorization: `Bearer ${server.token}`, Accept: "application/json" },
      // A redirect would carry the request, and maybe the token, elsewhere;
      // it is reported as an unexpected answer instead.
      redirect: "manual",
    });
    status = res.status;
    text = await res.text();
  } catch (err) {
    throw new CliError("unreachable", t("unreachable", { url: server.url, reason: networkReason(err) }), 1);
  }
  try {
    return { status, body: JSON.parse(text) };
  } catch {
    return { status, body: undefined };
  }
}

// The code of a slidev-spot error body, {"error":{"code":...}}, when it has
// the shape of one; undefined for anything else.
export function errorCodeOf(body: unknown): string | undefined {
  if (!isRecord(body) || !isRecord(body.error)) return undefined;
  const code = body.error.code;
  return typeof code === "string" && /^[a-z][a-z0-9_]{0,63}$/.test(code) ? code : undefined;
}
