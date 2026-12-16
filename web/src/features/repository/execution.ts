import type { components } from "../../generated/api";
type Models = components["schemas"];
export type Result = Models["ManualResult"];
export type Step = Models["StepResult"];

export function suggested(steps: Step[]): Result["status"] | "" {
  if (steps.some((s) => s.status === "failed")) return "failed";
  if (steps.some((s) => s.status === "blocked")) return "blocked";
  if (steps.every((s) => s.status === "skipped")) return "skipped";
  if (steps.some((s) => s.status === "untested")) return "";
  return "passed";
}

export function canSave(steps: Step[], status: string) {
  return (
    !!status &&
    !(status === "passed" && steps.some((s) => s.status === "failed" || s.status === "blocked")) &&
    steps.every((s) => s.status !== "blocked" || s.comment.trim() !== "")
  );
}
