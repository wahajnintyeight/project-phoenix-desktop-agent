import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import ts from "typescript";

const source = await readFile(new URL("./tool-words.ts", import.meta.url), "utf8");
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
const { toolWords } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString("base64")}`);
const own = (toolName, input) => toolWords({ server: "phoenix-tools", toolName, input, text: `phoenix-tools › ${toolName}` });

assert.equal(own("browser_read"), "Reading the page");
assert.equal(own("browser_navigate", '{"tab_id":1,"url":"https://www.example.com/a?b"}'), "Opening example.com");
assert.equal(own("browser_navigate", "{"), "Opening a page");
assert.equal(own("github_create_issue"), "Github create issue");
assert.equal(own("constructor"), "Constructor");
assert.equal(toolWords({ server: "phoenix-files", toolName: "files_write" }), "Saving a file");
// Someone else's server keeps its own name on the step.
assert.equal(toolWords({ server: "other", toolName: "files_delete", text: "other › files_delete" }), "other › files_delete");
assert.equal(toolWords({}), "Working…");

// Every tool Phoenix's browser and desktop servers publish has wording.
for (const file of ["../../internal/browser/mcp.go", "../../internal/desktop/tools.go"]) {
  const go = await readFile(new URL(file, import.meta.url), "utf8");
  const names = new Set([...go.matchAll(/"((?:browser|desktop)_[a-z_]+)"/g)].map((m) => m[1]));
  assert.ok(names.size > 5, file);
  for (const name of names) assert.ok(source.includes(`${name}:`), `no wording for ${name}`);
}
console.log("ok: tool words");
