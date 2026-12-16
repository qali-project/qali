import { expect, it } from "vitest";
import { canSave, suggested, type Step } from "./execution";
it("suggests failure before blockage and requires an explanation for blocked steps", () => {
  const steps: [Step, Step] = [
    { status: "blocked", comment: " " },
    { status: "failed", comment: "" },
  ];
  expect(suggested(steps)).toBe("failed");
  expect(canSave(steps, "failed")).toBe(false);
  steps[0].comment = "offline";
  expect(canSave(steps, "failed")).toBe(true);
  expect(canSave(steps, "passed")).toBe(false);
  steps.pop();
  expect(suggested(steps)).toBe("blocked");
  steps[0].status = "untested";
  expect(suggested(steps)).toBe("");
  steps[0].status = "skipped";
  expect(suggested(steps)).toBe("skipped");
});
