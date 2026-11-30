// Uploading a deck. Not written yet: this version only checks the command
// line and the settings, then says so.

import type { Translate } from "./i18n.js";
import { CliError, type Published } from "./output.js";
import type { PublishRequest } from "./run.js";

export async function publish(req: PublishRequest, t: Translate): Promise<Published> {
  throw new CliError("not_available", t("not_available", { name: req.name, url: req.url }), 1);
}
