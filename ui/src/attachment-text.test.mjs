import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import ts from "typescript";

const source = await readFile(new URL("./attachment-text.ts", import.meta.url), "utf8");
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
const { withAttachments, splitAttachments } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString("base64")}`);

const paths = ["attachments/resume.pdf", 'attachments/a "quoted" name.txt'];
for (const text of ["Apply with these", "", "two\n\nparagraphs"]) {
  assert.deepEqual(splitAttachments(withAttachments(text, paths)), { text, paths });
}
assert.equal(withAttachments("hi", []), "hi");
for (const text of ["hi", "Attached files:\nnot a file line", "see Attached files:\n@File:\"x\"", 'Attached files:\n@File:"x"\nand more']) {
  assert.deepEqual(splitAttachments(text), { text, paths: [] }, text);
}
