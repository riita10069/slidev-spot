// Deleting a deck: DELETE /api/decks/<id>, which removes the deck with every
// version, share link and view. Only its owner may; the server answers a
// deck of anyone else's as it answers a missing one, and so does the CLI.
// Without --yes the CLI first asks on the terminal, naming the deck.

import { call, errorCodeOf, isRecord, type Server } from "./api.js";
import type { MessageKey, Translate } from "./i18n.js";
import { CliError, oneLine } from "./output.js";

export interface DeleteRequest extends Server {
  // The deck's id, as the server made it (16 lowercase hex digits).
  id: string;
  // --yes: delete without asking.
  yes: boolean;
}

// The server's error codes and the message for each; any other code gets
// delete_refused_other.
const refusals: Record<string, MessageKey> = {
  not_found: "delete_not_found",
  invalid_token: "refused_token",
  unauthenticated: "refused_token",
  // The server refuses OAuth access tokens for deleting.
  forbidden: "delete_refused_forbidden",
  internal: "delete_refused_internal",
};

function endpointOf(req: DeleteRequest): URL {
  // Relative to the URL as a directory, as for publish and search.
  return new URL(`api/decks/${req.id}`, req.url + "/");
}

// The error for an answer that is not a success: the server's code with its
// message, or unexpected_response for an answer with no error body.
function refusal(req: DeleteRequest, status: number, body: unknown, t: Translate): CliError {
  const code = errorCodeOf(body);
  if (code === undefined) return unexpected(req, status, t);
  const key = Object.hasOwn(refusals, code) ? (refusals[code] as MessageKey) : "delete_refused_other";
  return new CliError(code, t(key, { url: req.url, id: req.id, status: String(status), code }), 1);
}

function unexpected(req: DeleteRequest, status: number, t: Translate): CliError {
  return new CliError("unexpected_response", t("unexpected_response", { url: req.url, status: String(status) }), 1);
}

// The same error as the server's 404, for a deck that is there but not the
// caller's: the two cannot be told apart.
function notFound(req: DeleteRequest, t: Translate): CliError {
  return refusal(req, 404, { error: { code: "not_found" } }, t);
}

function confirmed(answer: string | undefined): boolean {
  const a = answer?.trim().toLowerCase();
  return a === "y" || a === "yes";
}

// Looks the deck up and asks whether to delete it, naming its title (passed
// through mask) and id. Throws not_found unless the caller owns it, and
// not_confirmed unless the answer is y or yes; it sends no DELETE.
export async function confirmDelete(
  req: DeleteRequest,
  t: Translate,
  prompt: { ask(question: string): Promise<string | undefined> },
  mask: (text: string) => string,
): Promise<void> {
  const { status, body } = await call(req, endpointOf(req), { method: "GET" }, t);
  if (status !== 200) throw refusal(req, status, body, t);
  if (!isRecord(body) || typeof body.title !== "string" || typeof body.owner !== "boolean") throw unexpected(req, status, t);
  if (!body.owner) throw notFound(req, t);
  const question = mask(oneLine(t("delete_confirm", { title: body.title, id: req.id })));
  if (!confirmed(await prompt.ask(`slidev-spot: ${question} `))) {
    throw new CliError("not_confirmed", t("delete_not_confirmed", { id: req.id }), 1);
  }
}

export async function deleteDeck(req: DeleteRequest, t: Translate): Promise<void> {
  const { status, body } = await call(req, endpointOf(req), { method: "DELETE" }, t);
  if (status === 204 || status === 200) return;
  throw refusal(req, status, body, t);
}
