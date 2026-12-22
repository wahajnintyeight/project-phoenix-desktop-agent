// Plain wording for tool calls, so a step reads as something Phoenix did and not as a function
// name. Phoenix's own tools are named here; anything else is spelled out from its name.

const WORDS: Record<string, string> = {
  browser_tabs: "Checking open tabs", browser_read: "Reading the page", browser_snapshot: "Looking at the page's controls",
  browser_screenshot: "Taking a screenshot", browser_click: "Clicking", browser_click_text: "Clicking", browser_type: "Typing", browser_fill: "Filling in a field",
  browser_fill_form: "Filling in the form", browser_validate_form: "Checking the form", browser_upload: "Attaching a file",
  browser_extract: "Reading the whole page", browser_links: "Collecting links",
  browser_select: "Choosing an option", browser_press: "Pressing a key", browser_scroll: "Scrolling", browser_drag: "Dragging",
  browser_wait: "Waiting for the page", browser_navigate: "Opening a page", browser_open_tab: "Opening a tab", browser_open: "Opening a tab",
  browser_close_tab: "Closing a tab", browser_switch_tab: "Switching tab", browser_back: "Going back",
  browser_forward: "Going forward", browser_reload: "Reloading the page", browser_copy: "Copying", browser_paste: "Pasting",
  desktop_apps: "Finding an app", desktop_launch: "Opening an app", desktop_windows: "Checking open windows",
  desktop_restore: "Restoring a window", desktop_screenshot: "Looking at an app", desktop_snapshot: "Reading an app's controls",
  desktop_click: "Clicking in an app", desktop_scroll: "Scrolling in an app", desktop_drag: "Dragging in an app",
  desktop_type: "Typing in an app", desktop_set_value: "Filling in a field in an app", desktop_press: "Pressing keys in an app",
  desktop_copy: "Copying from an app", desktop_paste: "Pasting into an app",
  desktop_clipboard_read: "Reading the clipboard", desktop_clipboard_write: "Writing to the clipboard",
  files_list: "Looking through Files", files_read: "Reading a file", files_read_pdf: "Reading a PDF",
  files_read_spreadsheet: "Reading a spreadsheet", files_export_pdf: "Creating a PDF", files_write: "Saving a file",
  files_mkdir: "Creating a folder", files_move: "Moving a file", files_copy: "Copying a file", files_delete: "Moving a file to the trash",
  files_search: "Searching Files", files_find: "Finding a saved file", files_set_info: "Labelling a file", files_save_url: "Downloading a file",
  applications_log: "Recording an application", applications_list: "Checking past applications", jobs_search: "Searching for jobs",
  user_profile: "Reading your profile notes", memory_remember: "Saving to memory",
  learning_search: "Checking what it has learned", learning_propose: "Suggesting a lesson",
};

export interface ToolCall { server?: string; toolName?: string; text?: string; input?: string }

const HOST = /"url"\s*:\s*"https?:\/\/(?:www\.)?([^/"?#:]{1,80})/i;

export function toolWords(call: ToolCall): string {
  const { server = "", toolName = "" } = call;
  // Only Phoenix's own servers: another server's "files_delete" must not borrow our wording.
  if (toolName && /^phoenix(-|$)/.test(server)) {
    const known = Object.hasOwn(WORDS, toolName) ? WORDS[toolName] : undefined;
    if (known) {
      const host = toolName === "browser_navigate" || toolName.startsWith("browser_open") ? HOST.exec(call.input ?? "")?.[1] : undefined;
      return host ? `Opening ${host}` : known;
    }
    const words = toolName.replaceAll("_", " ");
    return words.charAt(0).toUpperCase() + words.slice(1);
  }
  return call.text || toolName || "Working…";
}
