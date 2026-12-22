// The Live control panel: its own window, talking to Go with "x" messages and receiving
// JSON events. All text from the session is set with textContent.

import { send } from "./protocol";
import { initTheme } from "./themes";

type Scope = { kind: string; monitor: number; window: number };
type Engine = { engine: string; name: string; level: string; summary: string; note: string; model: string; provider: string };
type Setup = { engines: Engine[]; default: string; scopes: { label: string; scope: Scope }[]; stopKey: string };
type Usage = { inputTokens: number; outputTokens: number; cachedTokens: number; costUsd: number; reported: boolean; bytesSent: number };
type Status = {
  session: string; state: string; mode: string; instruction: string; message: string; action: string; app: string;
  engine: string; level: string; levelNote: string; turns: number; actions: number; usage: Usage;
  review?: { id: number; action: string; reason: string; app: string };
};
type Latency = { count: number; p50: number; p95: number; p99: number; max: number };
type Report = {
  seconds: number; stages: Record<string, Latency>; counters: Record<string, number>;
  process: { cpuSeconds: number; workingMB: number; heapMB: number; goroutines: number };
};

declare global {
  interface Window {
    __live?: (payload: string) => void;
  }
}

const $ = <T extends HTMLElement = HTMLElement>(id: string): T => document.getElementById(id) as T;
const task = $<HTMLTextAreaElement>("task");
const say = $<HTMLTextAreaElement>("say");
const scope = $<HTMLSelectElement>("scope");
const engine = $<HTMLSelectElement>("engine");
const model = $<HTMLInputElement>("model");
const effort = $<HTMLSelectElement>("effort");
const stopShortcut = $<HTMLSelectElement>("stop-shortcut");
const start = $<HTMLButtonElement>("start");
const log = $("log");

const labels: Record<string, string> = {
  starting: "Starting", observing: "Looking", thinking: "Thinking", acting: "Acting", verifying: "Checking",
  waiting_for_application: "Waiting for the app", waiting_for_user: "Waiting for you", paused: "Paused",
  interrupted: "You have control", recovering: "Recovering", completed: "Done", failed: "Failed",
  stopping: "Stopping", stopped: "Stopped",
};
const holding = new Set(["paused", "interrupted", "waiting_for_user"]);

const scopes: Scope[] = [];
let engines: Engine[] = [];
let state = "stopped";
let reviewID = 0;

// ── remembered choices ──────────────────────────────────────────────────
type Saved = {
  mode: string; speed: string; quality: string; engine: string; effort: string; stopKey: string; models: Record<string, string>;
};
const saved: Saved = { mode: "act", speed: "fast", quality: "balanced", engine: "", effort: "low", stopKey: "", models: {} };
try {
  Object.assign(saved, JSON.parse(localStorage.getItem("phoenix.live") ?? "{}") as Partial<Saved>);
} catch { /* defaults */ }
function remember(): void {
  try { localStorage.setItem("phoenix.live", JSON.stringify(saved)); } catch { /* this session only */ }
}

function choose(group: string, value: string): void {
  document.querySelectorAll<HTMLButtonElement>(`[data-choice="${group}"] [data-value]`).forEach((b) => {
    b.setAttribute("aria-checked", String(b.dataset["value"] === value));
  });
}

function showError(text: string): void {
  const box = $("error");
  box.textContent = text;
  box.hidden = text === "";
}

/** How an engine sees the screen, in plain words. The level itself is under More options. */
function sees(level: string): string {
  return level === "A" ? "Watches a live stream of what you share, about one picture a second."
    : level === "B" ? "Sees a new screenshot each turn, and remembers the session. Not live video."
      : "Sees one screenshot at a time, with a short summary of what came before. Not live video.";
}

function describeEngine(): void {
  const e = engines.find((x) => x.engine === engine.value);
  $("engine-info").textContent = e ? sees(e.level) : "";
  $("engine-note").textContent = e ? `Level ${e.level}. ${e.summary} ${e.note}` : "";
  model.placeholder = e?.model ? `Saved: ${e.model}` : "The provider's default";
  model.value = saved.models[engine.value] ?? "";
}

function applySetup(setup: Setup): void {
  engines = setup.engines;
  engine.replaceChildren(...engines.map((e) => new Option(`${e.name} (${e.level === "A" ? "live stream" : "screenshots"})`, e.engine)));
  const wanted = saved.engine || setup.default;
  engine.value = engines.some((e) => e.engine === wanted) ? wanted : "claude";
  const before = scope.selectedOptions[0]?.textContent;
  scopes.length = 0;
  scopes.push(...setup.scopes.map((s) => s.scope));
  // Nothing is preselected: what the agent may see is always the user's own choice.
  scope.replaceChildren(new Option("Choose a window or screen", ""), ...setup.scopes.map((s, i) => new Option(s.label, String(i))));
  const again = setup.scopes.findIndex((s) => s.label === before);
  if (again >= 0) scope.value = String(again);
  $("stopkey").textContent = setup.stopKey;
  describeEngine();
}

function applyStatus(s: Status): void {
  state = s.state;
  const over = s.state === "stopped";
  $("setup").hidden = !over;
  $("session").hidden = over;
  start.disabled = false;
  $("state").textContent = s.mode === "guide" && s.state === "waiting_for_application"
    ? "Your turn" : labels[s.state] ?? s.state;
  $("dot").dataset["tone"] = s.state === "completed" ? "ok" : s.state === "failed" ? "error"
    : over || holding.has(s.state) ? "" : "busy";
  $("instruction").textContent = s.instruction;
  $("step").textContent = s.message || s.action;
  $("app").textContent = [s.app && `In front: ${s.app}`, `${s.engine}, level ${s.level}`].filter(Boolean).join(" · ");
  $("pause").textContent = holding.has(s.state) ? "Resume" : "Pause";
  $<HTMLButtonElement>("pause").disabled = s.state === "completed";
  choose("live-mode", s.mode);

  const review = s.review;
  $("review").hidden = !review;
  if (review) {
    $("review-action").textContent = review.app ? `${review.action} in ${review.app}` : review.action;
    $("review-reason").textContent = review.reason;
    if (review.id !== reviewID) $("approve").focus();
  }
  reviewID = review?.id ?? 0;

  const u = s.usage;
  const tokens = u.reported ? `${u.inputTokens} tokens in (${u.cachedTokens} cached), ${u.outputTokens} out` : "token use not reported";
  const cost = u.costUsd > 0 ? `, about $${u.costUsd.toFixed(4)}` : "";
  $("usage").textContent = `${s.turns} turns, ${s.actions} actions, ${tokens}${cost}, ${(u.bytesSent / 1024).toFixed(0)} KB of pictures and text sent. ${s.levelNote}`;
}

function addNote(n: { kind: string; text: string }): void {
  const item = document.createElement("li");
  item.dataset["kind"] = n.kind;
  item.textContent = n.text;
  log.append(item);
  while (log.childElementCount > 80) log.firstElementChild?.remove();
  item.scrollIntoView({ block: "nearest" });
}

function applyReport(r: Report): void {
  const body = $("report").querySelector("tbody") as HTMLTableSectionElement;
  body.replaceChildren(...Object.entries(r.stages).sort().map(([name, l]) => {
    const row = document.createElement("tr");
    for (const value of [name.replaceAll("_", " "), l.p50, l.p95, l.p99, l.count]) {
      const cell = document.createElement("td");
      cell.textContent = typeof value === "number" ? String(Math.round(value * 10) / 10) : value;
      row.append(cell);
    }
    return row;
  }));
  $("report").hidden = false;
  const p = r.process;
  const fps = r.seconds > 0 ? (r.counters["captures"] ?? 0) / r.seconds : 0;
  $("process").textContent = `${r.seconds.toFixed(0)} s, ${fps.toFixed(1)} captures a second, ${p.cpuSeconds.toFixed(1)} s of processor time, ${p.workingMB.toFixed(0)} MB in memory, ${p.goroutines} goroutines. GPU use is not measured.`;
}

window.__live = (payload: string) => {
  const event = JSON.parse(payload) as { t: string; d: unknown };
  switch (event.t) {
    case "setup": applySetup(event.d as Setup); break;
    case "status": applyStatus(event.d as Status); break;
    case "note": addNote(event.d as { kind: string; text: string }); break;
    case "report": applyReport(event.d as Report); break;
    case "task": offerTask(event.d as string); break;
    case "ended":
      applyReport(event.d as Report);
      send("x", "refresh");
      break;
    case "error":
      start.disabled = false;
      $("state").textContent = state === "stopped" ? "Ready" : (labels[state] ?? state);
      showError(event.d as string);
      break;
  }
};

/** A task typed on the start page. During a session it becomes a new instruction to send. */
function offerTask(text: string): void {
  const box = state === "stopped" ? task : say;
  box.value = text;
  box.focus();
}

// ── what the user does ──────────────────────────────────────────────────
function submitSetup(): void {
  const chosen = scope.value === "" ? undefined : scopes[Number(scope.value)];
  const instruction = task.value.trim();
  if (!chosen || !instruction) {
    (instruction ? scope : task).focus();
    return;
  }
  showError("");
  log.replaceChildren();
  start.disabled = true;
  $("state").textContent = "Starting";
  send("x", "start", JSON.stringify({
    instruction, scope: chosen, engine: engine.value, model: model.value.trim(), effort: effort.value,
    mode: saved.mode, speed: saved.speed, quality: saved.quality, stopKey: saved.stopKey,
  }));
}

function steer(): void {
  const text = say.value.trim();
  if (!text) return;
  send("x", "steer", text);
  say.value = "";
}

document.addEventListener("click", (e) => {
  const button = (e.target as Element | null)?.closest<HTMLButtonElement>("button");
  if (!button) return;
  const group = button.closest<HTMLElement>("[data-choice]")?.dataset["choice"];
  const value = button.dataset["value"];
  if (group && value) {
    choose(group, value);
    if (group === "live-mode") {
      send("x", "mode", value);
    } else {
      saved[group as "mode" | "speed" | "quality"] = value;
      remember();
    }
    return;
  }
  switch (button.id) {
    case "refresh": send("x", "refresh"); break;
    case "pause": send("x", holding.has(state) ? "resume" : "pause"); break;
    case "stop": send("x", "stop"); break;
    case "clear": send("x", "clear"); break;
    case "measure": send("x", "report"); break;
    case "approve": send("x", "approve", String(reviewID), "1"); break;
    case "deny": send("x", "approve", String(reviewID), "0"); break;
  }
});

$("setup").addEventListener("submit", (e) => { e.preventDefault(); submitSetup(); });
$("steer").addEventListener("submit", (e) => { e.preventDefault(); steer(); });
for (const [box, submit] of [[task, submitSetup], [say, steer]] as const) {
  box.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
      e.preventDefault();
      submit();
    }
  });
}
engine.addEventListener("change", () => { saved.engine = engine.value; remember(); describeEngine(); });
model.addEventListener("change", () => { saved.models[engine.value] = model.value.trim(); remember(); });
effort.addEventListener("change", () => { saved.effort = effort.value; remember(); });
stopShortcut.addEventListener("change", () => { saved.stopKey = stopShortcut.value; remember(); });

initTheme();
choose("mode", saved.mode);
choose("speed", saved.speed);
choose("quality", saved.quality);
effort.value = saved.effort;
stopShortcut.value = saved.stopKey;
send("x", "ready");
task.focus();
