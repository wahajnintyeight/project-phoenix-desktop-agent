import { el } from "./dom";
import { icon } from "./icons";
import type { ChatEvent } from "./chat";
import { toolWords } from "./tool-words";

/**
 * Consecutive tool calls fold into one collapsed row, so a long run reads as a single line of
 * progress ("Clicking Apply · 7 steps") instead of a wall of cards. Opening it shows each step.
 */
export class StepGroup {
  readonly box = el("details", "chat-steps") as HTMLDetailsElement;
  readonly #label = el("span", "chat-steps-label");
  readonly #count = el("span", "chat-steps-count");
  readonly body = el("div", "chat-steps-body");
  #total = 0;
  #failed = 0;
  #latest = "";
  readonly #titles = new Set<string>(); // what was done, for the line left behind
  /** Live until the run ends: between two tool calls the agent is still working, so the row
   *  keeps naming the latest step instead of flipping to "Used N tools" and back. */
  #live = true;

  constructor() {
    const summary = document.createElement("summary");
    const chevron = icon("chevronRight", 14);
    chevron.classList.add("chat-steps-chevron");
    summary.append(el("span", "chat-spinner"), this.#label, this.#count, chevron);
    this.box.append(summary, this.body);
    this.#render();
  }

  start(title: string): void {
    this.#total++;
    this.#latest = title;
    this.#titles.add(title);
    this.#render();
  }

  finish(failed: boolean): void {
    if (failed) this.#failed++;
    this.#render();
  }

  /** The run ended: nothing is running any more, whatever Go last reported. */
  settle(): void {
    this.#live = false;
    this.#render();
  }

  #render(): void {
    const running = this.#live;
    this.box.dataset["state"] = running ? "running" : this.#failed ? "failed" : "done";
    this.#label.textContent = running ? this.#latest || "Working…" : [...this.#titles].join(", ") || "No steps";
    this.#label.title = running ? "" : this.#label.textContent;
    const bits = [`${this.#total} ${this.#total === 1 ? "step" : "steps"}`];
    if (this.#failed) bits.push(`${this.#failed} failed`);
    this.#count.textContent = bits.join(" · ");
  }
}

export function prettyToolText(value: string): string {
  try { return JSON.stringify(JSON.parse(value), null, 2) ?? value; } catch { return value; }
}

export function stepTitle(ev: ChatEvent): string { return toolWords(ev); }
