// Finding decks: GET /api/decks with the words as q and the tag as tag, the
// same search as the home page's, over the decks the token's user can see.
// With neither it lists all of them, the latest updated first.

import { call, errorCodeOf, isRecord, type Server } from "./api.js";
import type { MessageKey, Translate } from "./i18n.js";
import { CliError, type Found } from "./output.js";

export interface SearchRequest extends Server {
  // The words, separated by spaces, and the tag; "" for none.
  words: string;
  tag: string;
}

// The server's error codes and the message for each; any other code gets
// search_refused_other.
const refusals: Record<string, MessageKey> = {
  invalid_token: "refused_token",
  unauthenticated: "refused_token",
  invalid_request: "search_refused_request",
  internal: "search_refused_internal",
};

function foundOf(item: unknown): Found | undefined {
  if (!isRecord(item) || !["id", "name", "title", "url"].every((k) => typeof item[k] === "string")) return undefined;
  const tags = item.tags ?? [];
  if (!Array.isArray(tags) || !tags.every((x) => typeof x === "string")) return undefined;
  if (item.snippet !== undefined && typeof item.snippet !== "string") return undefined;
  const deck: Found = { id: item.id as string, name: item.name as string, title: item.title as string, tags, url: item.url as string };
  if (typeof item.snippet === "string" && item.snippet !== "") deck.snippet = item.snippet;
  return deck;
}

export async function search(req: SearchRequest, t: Translate): Promise<Found[]> {
  // Relative to the URL as a directory, as for publish.
  const endpoint = new URL("api/decks", req.url + "/");
  if (req.words !== "") endpoint.searchParams.set("q", req.words);
  if (req.tag !== "") endpoint.searchParams.set("tag", req.tag);
  const { status, body } = await call(req, endpoint, { method: "GET" }, t);
  if (status === 200) {
    const decks = isRecord(body) && Array.isArray(body.decks) ? body.decks.map(foundOf) : undefined;
    if (decks !== undefined && decks.every((d) => d !== undefined)) return decks as Found[];
  } else {
    const code = errorCodeOf(body);
    if (code !== undefined) {
      const key = Object.hasOwn(refusals, code) ? (refusals[code] as MessageKey) : "search_refused_other";
      throw new CliError(code, t(key, { url: req.url, status: String(status), code }), 1);
    }
  }
  throw new CliError("unexpected_response", t("unexpected_response", { url: req.url, status: String(status) }), 1);
}
