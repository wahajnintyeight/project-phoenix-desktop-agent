// Runs every ui/src/*.test.mjs as its own process; exits nonzero if any fail.
import { readdirSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { fileURLToPath } from "node:url";
const dir = new URL("../ui/src/", import.meta.url);
let failed = 0;
for (const name of readdirSync(dir).filter((n) => n.endsWith(".test.mjs")).sort()) {
  const r = spawnSync(process.execPath, [fileURLToPath(new URL(name, dir))], { stdio: "inherit" });
  if (r.status !== 0) { failed++; console.error(`FAIL ${name}`); }
}
process.exit(failed ? 1 : 0);
