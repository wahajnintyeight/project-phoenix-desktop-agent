// <ph-attachments>: files the user hands to the agent from the chat. Each one is saved straight
// into the Files library (folder "attachments") as soon as it is picked, dropped or pasted; the
// message then only names it. Removing a chip takes it off the message, not out of Files.
import { el, toBase64 } from "./dom";
import { icon } from "./icons";
import { send } from "./protocol";

const CHUNK = 512 * 1024;
const MAX_SIZE = 100 * 1024 * 1024;
const MAX_FILES = 10;

interface Item { id: string; name: string; size: number; path?: string; error?: string }

const sizeText = (n: number): string => (n < 1024 ? `${n} B` : n < 1 << 20 ? `${Math.round(n / 1024)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`);

/** The chips shown under a sent message. */
export function attachmentList(paths: string[]): HTMLElement {
  const list = el("ul", "attach-sent");
  list.setAttribute("aria-label", "Attached files");
  for (const path of paths) {
    const item = el("li", "attach-chip");
    item.title = `Saved in Files: ${path}`;
    item.append(icon("file", 14), el("span", "attach-name", path.slice(path.lastIndexOf("/") + 1)));
    list.append(item);
  }
  return list;
}

export class PhAttachments extends HTMLElement {
  readonly button = el("button", "attach-btn");
  readonly #picker = document.createElement("input");
  #items: Item[] = [];
  #next = 0;
  #queue: Promise<void> = Promise.resolve(); // one upload at a time keeps memory flat

  constructor() {
    super();
    this.button.type = "button";
    this.button.title = "Attach files (saved to Files)";
    this.button.setAttribute("aria-label", "Attach files");
    this.button.append(icon("paperclip", 16));
    this.#picker.type = "file";
    this.#picker.multiple = true;
    this.button.addEventListener("click", () => this.#picker.click(), { passive: true });
    this.#picker.addEventListener("change", () => {
      this.add(Array.from(this.#picker.files ?? []));
      this.#picker.value = ""; // picking the same file again still counts
    });
  }

  connectedCallback(): void {
    this.setAttribute("role", "list");
    this.setAttribute("aria-label", "Files to send");
    this.#render();
  }

  /** True while a file is still being saved; sending waits for it. */
  get busy(): boolean { return this.#items.some((i) => !i.path && !i.error); }
  get paths(): string[] { return this.#items.flatMap((i) => (i.path ? [i.path] : [])); }

  add(files: File[]): void {
    for (const file of files) {
      if (this.#items.length >= MAX_FILES) break;
      const item: Item = { id: `a${Date.now().toString(36)}-${++this.#next}`, name: file.name || "file", size: file.size };
      this.#items.push(item);
      if (file.size > MAX_SIZE) item.error = "Larger than 100 MB";
      else this.#queue = this.#queue.then(() => this.#upload(item, file));
    }
    this.#changed();
  }

  /** Go's answer once a file is saved, or why it was not. */
  set result(r: { id: string; path?: string; error?: string }) {
    const item = this.#items.find((i) => i.id === r.id);
    if (!item) return;
    if (r.path) item.path = r.path;
    else item.error = r.error || "Could not be saved";
    this.#changed();
  }

  /** Drops the chips once their files have gone out with a message. */
  sent(): void {
    this.#items = this.#items.filter((i) => !i.path);
    this.#changed();
  }

  async #upload(item: Item, file: File): Promise<void> {
    try {
      let seq = 0;
      for (let off = 0; off < file.size || seq === 0; off += CHUNK) {
        if (!this.#items.includes(item)) {
          send("g", "attach-cancel", item.id);
          return;
        }
        const last = off + CHUNK >= file.size;
        const b64 = toBase64(await file.slice(off, off + CHUNK).arrayBuffer());
        send("g", "attach", item.id, item.name, String(seq++), last ? "1" : "0", b64);
        if (last) break;
      }
    } catch {
      send("g", "attach-cancel", item.id);
      this.result = { id: item.id, error: "Could not be read" };
    }
  }

  #changed(): void {
    this.#render();
    this.dispatchEvent(new Event("change", { bubbles: true }));
  }

  #render(): void {
    this.hidden = this.#items.length === 0;
    this.replaceChildren(...this.#items.map((item) => {
      const chip = el("div", "attach-chip");
      chip.setAttribute("role", "listitem");
      chip.dataset["state"] = item.error ? "error" : item.path ? "ready" : "saving";
      chip.title = item.error ?? (item.path ? `Saved in Files: ${item.path}` : "Saving to Files…");
      const remove = el("button", "attach-remove");
      remove.type = "button";
      remove.setAttribute("aria-label", `Remove ${item.name} from this message`);
      remove.append(icon("close", 12));
      remove.addEventListener("click", () => {
        this.#items = this.#items.filter((i) => i !== item);
        this.#changed();
      }, { passive: true });
      chip.append(
        item.path || item.error ? icon("file", 14) : el("span", "chat-spinner"),
        el("span", "attach-name", item.name),
        el("span", "attach-note", item.error ?? (item.path ? sizeText(item.size) : "Saving…")),
        remove,
      );
      return chip;
    }));
  }
}

customElements.define("ph-attachments", PhAttachments);
