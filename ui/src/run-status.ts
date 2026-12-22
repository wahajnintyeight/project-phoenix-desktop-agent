// <ph-run-status>: the progress of the current run, pinned above the conversation so it stays
// in view however far the chat has scrolled. One line says what is happening and for how long;
// opening it lists every step. When the agent waits for an answer, it leads to the question.
import type { ChatEvent } from "./chat";
import { stepTitle } from "./chat-steps";
import { el } from "./dom";
import { icon } from "./icons";
import { advance, clock, idleRun, isActive, stepCount, type RunEvent, type RunState, type RunStep } from "./run-log";

const WORDS: Record<RunStep["state"], string> = { running: "In progress", done: "Done", failed: "Failed", incomplete: "Not finished" };

export class PhRunStatus extends HTMLElement {
  #run: RunState = idleRun();
  #timer = 0;
  readonly #box = el("details", "run");
  readonly #mark = el("span", "run-mark");
  readonly #now = el("span", "run-now");
  readonly #count = el("span", "run-count");
  readonly #time = el("span", "run-time");
  readonly #review = el("button", "btn btn-primary btn-sm run-review", "Review");
  readonly #steps = el("ol", "run-steps");
  readonly #live = el("span", "sr-only");

  connectedCallback(): void {
    if (this.childElementCount > 0) return;
    this.hidden = true;
    const summary = document.createElement("summary");
    const chevron = icon("chevronDown", 14);
    chevron.classList.add("run-chevron");
    this.#mark.setAttribute("aria-hidden", "true");
    summary.append(this.#mark, this.#now, this.#count, this.#time, chevron);
    this.#box.append(summary, this.#steps);
    this.#review.type = "button";
    this.#review.addEventListener("click", () => {
      document.querySelector<HTMLElement>('[data-pane-btn="chat"]')?.click();
      const card = document.querySelector<HTMLElement>(".chat-approval:not([data-answered])");
      card?.scrollIntoView({ block: "center" });
      card?.querySelector<HTMLButtonElement>("button")?.focus();
    });
    this.#live.setAttribute("role", "status"); // phase changes only, not every step
    this.append(this.#box, this.#review, this.#live);
    this.#box.addEventListener("toggle", () => this.#drawSteps());
    document.addEventListener("chatevents", this.#onEvents);
  }

  disconnectedCallback(): void {
    document.removeEventListener("chatevents", this.#onEvents);
    window.clearInterval(this.#timer);
    this.#timer = 0;
  }

  readonly #onEvents = (e: Event): void => {
    const before = this.#run;
    for (const ev of (e as CustomEvent<ChatEvent[]>).detail) {
      this.#run = advance(this.#run, ev as RunEvent, (x) => stepTitle(x as ChatEvent), Date.now());
    }
    if (this.#run !== before) this.#draw(before);
  };

  #draw(before: RunState): void {
    const run = this.#run;
    const active = isActive(run);
    // A plain question answered without tools needs no record once it is over.
    this.hidden = run.phase === "idle" || (!active && stepCount(run) === 0);
    this.dataset["phase"] = run.phase;
    this.#now.textContent = run.now;
    const n = stepCount(run);
    this.#count.textContent = n ? `${n} ${n === 1 ? "step" : "steps"}` : "";
    this.#review.hidden = run.phase !== "waiting";
    if (run.phase !== before.phase) {
      this.#mark.replaceChildren(...(run.phase === "done" ? [icon("check", 12)] : []));
      this.#live.textContent = this.hidden ? "" : run.phase === "running" ? "Agent working" : run.now;
      if (run.phase === "idle" || before.phase === "idle") this.#box.open = false;
    }
    if (active && !this.#timer) this.#timer = window.setInterval(() => this.#tick(), 1000);
    if (!active && this.#timer) { window.clearInterval(this.#timer); this.#timer = 0; }
    this.#tick();
    if (run.steps !== before.steps) this.#drawSteps();
  }

  #tick(): void {
    const run = this.#run;
    this.#time.textContent = run.startedAt ? clock((run.endedAt || Date.now()) - run.startedAt) : "";
  }

  #drawSteps(): void {
    if (!this.#box.open) return;
    const run = this.#run;
    const rows = run.steps.map((step) => {
      const row = el("li", "run-step");
      row.dataset["state"] = step.state;
      const mark = el("span", "run-step-mark");
      if (step.state === "done") mark.append(icon("check", 10));
      if (step.state === "failed") mark.append(icon("close", 10));
      row.append(mark, el("span", "run-step-title", step.title), el("span", step.state === "failed" ? "run-step-word" : "sr-only", WORDS[step.state]));
      return row;
    });
    if (run.dropped) rows.unshift(el("li", "run-step run-step-note", `${run.dropped} earlier steps`));
    if (!rows.length) rows.push(el("li", "run-step run-step-note", "No actions yet. Steps appear here as the agent takes them."));
    this.#steps.replaceChildren(...rows);
    this.#steps.scrollTop = this.#steps.scrollHeight;
  }
}

customElements.define("ph-run-status", PhRunStatus);
