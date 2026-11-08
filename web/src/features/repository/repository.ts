import { problemCode } from "../../api/client";
import type { components } from "../../generated/api";

export type Suite = components["schemas"]["Suite"];
export type TestCase = components["schemas"]["TestCase"];
export type RepositoryPath = { workspaceId: string; projectId: string };
export const repositoryMessage = (problem: unknown) => {
  switch (problemCode(problem)) {
    case "version_mismatch":
      return "This item changed. Reload it before saving again; your edits are still here.";
    case "state_conflict":
      return "The operation conflicts with the current state. Check the parent suite, contents, or project archive status.";
    case "forbidden":
      return "You do not have permission to change this item.";
    case "not_found":
      return "This item no longer exists or you cannot access it.";
    case "invalid_input":
      return "Check the fields and limits. Ready cases need an action and expected result in every step.";
    default:
      return "The operation failed. Try again.";
  }
};
