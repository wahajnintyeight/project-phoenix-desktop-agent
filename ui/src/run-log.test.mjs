import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import ts from "typescript";

const source = await readFile(new URL("./run-log.ts", import.meta.url), "utf8");
const compiled = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022 } }).outputText;
const { advance, clock, idleRun, stepCount } = await import(`data:text/javascript;base64,${Buffer.from(compiled).toString("base64")}`);

const play = (events, from = idleRun()) => events.reduce((run, [ev, at = 0]) => advance(run, ev, (x) => x.text ?? "step", at), from);

// A run counts its steps, keeps their outcome and stops its clock.
let run = play([[{ k: "user" }, 1000], [{ k: "tool", toolId: "a", text: "Open" }], [{ k: "tool", toolId: "b", text: "Read" }],
  [{ k: "tool-result", toolId: "a" }], [{ k: "tool-result", toolId: "b", toolError: true }], [{ k: "delta", text: "x" }], [{ k: "done" }, 9000]]);
assert.equal(run.phase, "done");
assert.deepEqual(run.steps.map((s) => s.state), ["done", "failed"]);
assert.equal(run.endedAt - run.startedAt, 8000);

// Waiting for approval, then an answer.
run = play([[{ k: "user" }], [{ k: "tool", toolId: "a", text: "Click" }], [{ k: "approve", id: "1" }]]);
assert.equal(run.phase, "waiting");
assert.equal(advance(run, { k: "approved", decision: "allow" }, () => "", 0).phase, "running");

// Stopping never leaves a step looking as if it were still going, or as if it had worked.
assert.deepEqual(play([[{ k: "stopped" }, 5]], run).steps.map((s) => s.state), ["incomplete"]);

// A late event does not revive or relabel a finished run; a new message starts afresh.
const over = play([[{ k: "user" }, 1], [{ k: "done" }, 2]]);
assert.equal(advance(over, { k: "error" }, () => "", 3), over);
assert.equal(advance(over, { k: "tool-result", toolId: "a" }, () => "", 3), over);
assert.equal(stepCount(play([[{ k: "user" }, 4]], run)), 0);
assert.equal(play([[{ k: "reset" }]], run).phase, "idle");

// Bounded, with an honest count.
run = play(Array.from({ length: 250 }, (_, i) => [{ k: "tool", toolId: String(i), text: "t" }]));
assert.equal(run.steps.length, 200);
assert.equal(stepCount(run), 250);

assert.deepEqual([0, 8400, 760000, 3725000].map(clock), ["0:00", "0:08", "12:40", "1:02:05"]);
console.log("ok: run log");
