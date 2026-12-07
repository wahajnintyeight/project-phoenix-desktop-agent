// Messages the user has sent, recalled in the message box with the arrow keys as in a shell.
// Kept between restarts; a viewer without storage still gets this session's messages.
const KEY = "phoenix.inputHistory";
const LIMIT = 100;

export class InputHistory {
  #items: string[] = [];
  #at = -1; // the entry being shown; -1 while the user is writing their own text
  #draft = ""; // what was in the box before browsing started

  constructor() {
    try {
      const saved: unknown = JSON.parse(localStorage.getItem(KEY) ?? "[]");
      if (Array.isArray(saved)) this.#items = saved.filter((item): item is string => typeof item === "string").slice(-LIMIT);
    } catch { /* storage unavailable or unreadable */ }
  }

  get empty(): boolean { return this.#items.length === 0; }

  add(text: string): void {
    this.#at = -1;
    if (!text) return;
    this.#items = [...this.#items.filter((item) => item !== text), text].slice(-LIMIT);
    try { localStorage.setItem(KEY, JSON.stringify(this.#items)); } catch { /* ignore */ }
  }

  /**
   * The text an arrow key should put in the box, or null to leave the key to the caret.
   * Browsing starts with Up at the very start of the box, and goes on while the recalled
   * text is untouched and the caret is at either end of it.
   */
  step(key: "ArrowUp" | "ArrowDown", value: string, start: number, end: number): string | null {
    if (start !== end) return null;
    const browsing = this.#at >= 0 && this.#items[this.#at] === value;
    if (browsing ? start !== 0 && start !== value.length : key === "ArrowDown" || start !== 0) return null;
    if (key === "ArrowUp") {
      const next = browsing ? this.#at - 1 : this.#items.length - 1;
      if (next < 0) return null;
      if (!browsing) this.#draft = value;
      this.#at = next;
    } else {
      this.#at++;
      if (this.#at >= this.#items.length) {
        this.#at = -1;
        return this.#draft;
      }
    }
    return this.#items[this.#at]!;
  }
}
