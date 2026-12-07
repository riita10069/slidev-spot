// The terminal question delete asks before deleting: one answer, read from
// input with the question written on output, then the streams are let go.
// The end of the input (Ctrl-D) or an interrupt (Ctrl-C, which closes
// readline when nothing listens for its SIGINT) answers undefined, which is
// not a yes.

import { createInterface } from "node:readline/promises";

export async function askOn(input: NodeJS.ReadableStream, output: NodeJS.WritableStream, question: string): Promise<string | undefined> {
  const rl = createInterface({ input, output });
  try {
    let answered = false;
    return await new Promise<string | undefined>((resolve) => {
      rl.once("close", () => {
        // End the question's line, which no Enter ended.
        if (!answered) output.write("\n");
        resolve(undefined);
      });
      rl.question(question).then(
        (answer) => {
          answered = true;
          resolve(answer);
        },
        () => resolve(undefined),
      );
    });
  } finally {
    rl.close();
  }
}
