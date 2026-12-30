// The package as its users get it: packed, installed, imported and compiled.

import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";

test("the packed library is imported and compiled against", (t) => {
  const here = new URL("..", import.meta.url).pathname;
  const directory = mkdtempSync(join(tmpdir(), "webb-package-"));
  t.after(() => rmSync(directory, { recursive: true, force: true }));
  const run = (program: string, ...args: string[]) => execFileSync(program, args, { cwd: directory, encoding: "utf8" });

  const [packed] = JSON.parse(execFileSync("npm", ["pack", "--json", "--silent", "--pack-destination", directory], { cwd: here, encoding: "utf8" }));
  const files = packed.files.map((file: { path: string }) => file.path).sort();
  const parts = ["api", "client", "error", "index", "webhook"].flatMap((name) => [`dist/${name}.d.ts`, `dist/${name}.js`]);
  assert.deepEqual(files, ["LICENSE", "README.md", ...parts, "package.json"]);

  const installed = join(directory, "node_modules/@gotry-io/webb");
  mkdirSync(installed, { recursive: true });
  run("tar", "xzf", packed.filename, "-C", installed, "--strip-components", "1");
  writeFileSync(join(directory, "package.json"), '{"type": "module"}');
  writeFileSync(join(directory, "import.js"), 'import { Webb, WebbError, readWebhook } from "@gotry-io/webb"; console.log(typeof new Webb().scrape, WebbError.name, readWebhook.name);');
  writeFileSync(join(directory, "require.cjs"), 'console.log(typeof new (require("@gotry-io/webb").Webb)().scrape);');
  assert.equal(run("node", "import.js"), "function WebbError readWebhook\n");
  assert.equal(run("node", "require.cjs"), "function\n");

  // A program that is as strict as can be, and has the types of webb's package checked too.
  writeFileSync(join(directory, "program.ts"), `
    import { readWebhook, Webb, WebbError } from "@gotry-io/webb";
    import type { Change, Page } from "@gotry-io/webb";
    const webb: Webb = new Webb({ url: process.env["OTHER"] });
    const kept: string | undefined = undefined;
    for await (const change of webb.listChanges({ cursor: kept, wait: "1m" })) {
      const known: Change = change;
      if (known.kind === "changed" && known.error?.code === "not_found") break;
      if (known.kind === "of_tomorrow") break;
    }
    const page: Page = await webb.scrape({ url: "example.com", formats: ["markdown"], fields: { price: { selector: ".price" } } });
    const author: string | undefined = page.author;
    // @ts-expect-error
    await webb.scrape({ url: "example.com", formats: ["markup"] });
    // @ts-expect-error
    await webb.putMonitor("pricing", { urls: ["example.com"] });
    const event = readWebhook("whsec_", new Headers(), "");
    if (event.type === "test") console.log(event.data.message);
    else if (event.type === "crawl.ended") console.log(event.data.state);
    else console.log(event.data.kind, event.data.url);
    const error: unknown = author;
    if (error instanceof WebbError && error.status === 410) console.log(error.ways?.[0]?.proxy);
  `);
  mkdirSync(join(directory, "node_modules/@types"), { recursive: true });
  const options = ["--noEmit", "--strict", "--exactOptionalPropertyTypes", "--noUncheckedIndexedAccess", "--target", "es2024", "--module", "nodenext", "--types", "node", "--typeRoots", join(here, "node_modules/@types")];
  try {
    run("node", join(here, "node_modules/typescript/bin/tsc"), ...options, "program.ts");
  } catch (error) {
    assert.fail((error as { stdout: string }).stdout);
  }
});
