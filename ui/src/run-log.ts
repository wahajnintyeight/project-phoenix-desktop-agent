// What one agent run has done so far, worked out from the chat events Go sends. Pure, so it is
// tested without a browser; <ph-run-status> draws it.

export type StepState = "running" | "done" | "failed" | "incomplete";
export interface RunStep { id: string; title: string; state: StepState }
export type RunPhase = "idle" | "running" | "waiting" | "done" | "stopped" | "failed";

export interface RunState {
  phase: RunPhase;
  now: string; // what is happening, in a few words
  steps: RunStep[];
  dropped: number; // steps no longer listed, so a very long run stays bounded
  startedAt: number;
  endedAt: number;
}

/** The parts of a chat event this needs. */
export interface RunEvent {
  k: string;
  text?: string;
  toolId?: string;
  toolError?: boolean;
  decision?: string;
}

const MAX_STEPS = 200;

export const idleRun = (): RunState => ({ phase: "idle", now: "", steps: [], dropped: 0, startedAt: 0, endedAt: 0 });

export const isActive = (run: RunState): boolean => run.phase === "running" || run.phase === "waiting";

export function stepCount(run: RunState): number { return run.steps.length + run.dropped; }

/** Applies one event. `title` words a tool event for people. */
export function advance(run: RunState, ev: RunEvent, title: (ev: RunEvent) => string, at: number): RunState {
  const begin = (): RunState => ({ ...idleRun(), phase: "running", now: "Thinking", startedAt: at });
  const end = (phase: RunPhase, now: string): RunState => (isActive(run)
    ? { ...run, phase, now, endedAt: at, steps: run.steps.map((s) => (s.state === "running" ? { ...s, state: "incomplete" } : s)) }
    : run);

  switch (ev.k) {
    case "reset":
    case "restore":
      return idleRun();
    case "user":
      return begin();
    case "processing": {
      if (!ev.text) return run.phase === "running" ? { ...run, now: "Thinking" } : run;
      return { ...(isActive(run) ? run : begin()), now: ev.text };
    }
    case "start":
      return run.phase === "running" ? { ...run, now: "Thinking" } : run;
    case "tool": {
      const base = isActive(run) ? run : begin();
      const step: RunStep = { id: ev.toolId ?? "", title: title(ev), state: ev.toolId ? "running" : "done" };
      const steps = [...base.steps, step];
      const extra = Math.max(0, steps.length - MAX_STEPS);
      return { ...base, phase: "running", now: step.title, steps: steps.slice(extra), dropped: base.dropped + extra };
    }
    case "tool-result":
      if (!isActive(run) || !ev.toolId) return run;
      return {
        ...run, now: "Thinking",
        steps: run.steps.map((s) => (s.id === ev.toolId && s.state === "running" ? { ...s, state: ev.toolError ? "failed" : "done" } : s)),
      };
    case "approve":
      return { ...(isActive(run) ? run : begin()), phase: "waiting", now: "Waiting for your approval" };
    case "approved":
      return run.phase === "waiting" ? { ...run, phase: "running", now: ev.decision === "deny" ? "Continuing without that step" : "Thinking" } : run;
    case "delta":
      return run.phase === "running" && run.now !== "Writing the reply" ? { ...run, now: "Writing the reply" } : run;
    case "done": return end("done", "Finished");
    case "stopped": return end("stopped", "Stopped");
    case "error": return end("failed", "Ended with an error");
    default: return run;
  }
}

/** 0:08, 12:40, 1:02:05 */
export function clock(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const pad = (n: number): string => String(n).padStart(2, "0");
  const h = Math.floor(total / 3600);
  const m = Math.floor(total / 60) % 60;
  return h ? `${h}:${pad(m)}:${pad(total % 60)}` : `${m}:${pad(total % 60)}`;
}
