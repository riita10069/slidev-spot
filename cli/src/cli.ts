#!/usr/bin/env node
import { askOn } from "./prompt.js";
import { run } from "./run.js";

process.exitCode = await run(process.argv.slice(2), {
  env: process.env,
  cwd: process.cwd(),
  stdout: process.stdout,
  stderr: process.stderr,
  prompt: {
    // Asked on the terminal only: with stdin or stderr redirected, delete
    // needs --yes.
    interactive: Boolean(process.stdin.isTTY && process.stderr.isTTY),
    ask: (question) => askOn(process.stdin, process.stderr, question),
  },
});
