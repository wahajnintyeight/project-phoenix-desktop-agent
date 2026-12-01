// How a sent message names its attached files. The model reads these lines, and the chat turns
// them back into file chips when it draws the message (also after a restore).
const HEAD = "Attached files:";

export function withAttachments(text: string, paths: string[]): string {
  if (!paths.length) return text;
  const block = [HEAD, ...paths.map((p) => `@File:${JSON.stringify(p)}`)].join("\n");
  return text ? `${text}\n\n${block}` : block;
}

/** Splits a message back into what was typed and the attached paths. Anything else is left alone. */
export function splitAttachments(message: string): { text: string; paths: string[] } {
  const none = { text: message, paths: [] };
  const at = message.lastIndexOf(HEAD);
  if (at < 0 || (at > 0 && !message.slice(0, at).endsWith("\n\n"))) return none;
  const paths: string[] = [];
  for (const line of message.slice(at + HEAD.length).trim().split("\n")) {
    if (!line.startsWith("@File:")) return none;
    try {
      const path: unknown = JSON.parse(line.slice(6));
      if (typeof path !== "string") return none;
      paths.push(path);
    } catch {
      return none;
    }
  }
  return { text: message.slice(0, at).trimEnd(), paths };
}
