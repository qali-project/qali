import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { problemCode } from "../../api/client";
import { FormError } from "../../components/TextField";
import { useAuth } from "../auth/AuthContext";
import { useSensitive } from "../admin/StepUp";
import { can, ifMatch, type Project } from "../admin/workspace";
import { repositoryMessage, type RepositoryPath } from "./repository";

export function ProjectSettings({ path, project }: { path: RepositoryPath; project: Project }) {
  const { client } = useAuth();
  const queries = useQueryClient();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const sensitive = useSensitive(setError);
  if (!can(project, "projects.update") && !can(project, "projects.archive")) return null;
  const refresh = async () => {
    await Promise.all([
      queries.invalidateQueries({ queryKey: ["project", path.workspaceId, path.projectId] }),
      queries.invalidateQueries({ queryKey: ["projects", path.workspaceId] }),
      queries.invalidateQueries({ queryKey: ["cases", path] }),
    ]);
  };
  const lifecycle = async (action: "archive" | "unarchive" | "delete") => {
    setBusy(true);
    setError(undefined);
    try {
      const params = { path, header: { "If-Match": ifMatch(project.version) } };
      const result =
        action === "delete"
          ? await client.DELETE("/api/v1/workspaces/{workspaceId}/projects/{projectId}", { params })
          : action === "archive"
            ? await client.POST("/api/v1/workspaces/{workspaceId}/projects/{projectId}/archive", {
                params,
              })
            : await client.POST("/api/v1/workspaces/{workspaceId}/projects/{projectId}/unarchive", {
                params,
              });
      if (!result.response.ok) {
        if (problemCode(result.error) === "recent_mfa_required") return "recent_mfa_required";
        setError(repositoryMessage(result.error));
        return;
      }
      await refresh();
      if (action === "delete") await navigate(`/w/${path.workspaceId}/projects`);
    } catch {
      setError("The service is unavailable. Try again.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <button
        type="button"
        className="secondary"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        Project settings
      </button>
      {open && (
        <section aria-label="Project settings" className="panel">
          {can(project, "projects.update") && (
            <form
              key={project.version}
              onSubmit={(e) => {
                e.preventDefault();
                const data = new FormData(e.currentTarget);
                setBusy(true);
                setError(undefined);
                void (async () => {
                  try {
                    const visibility =
                      data.get("visibility") === "public" ? "public" : "restricted";
                    const result = await client.PUT(
                      "/api/v1/workspaces/{workspaceId}/projects/{projectId}",
                      {
                        params: { path, header: { "If-Match": ifMatch(project.version) } },
                        body: {
                          name: field(data, "name"),
                          code: field(data, "code"),
                          description: field(data, "description"),
                          visibility,
                        },
                      },
                    );
                    if (!result.data) {
                      setError(repositoryMessage(result.error));
                      return;
                    }
                    await refresh();
                  } catch {
                    setError("The service is unavailable. Try again.");
                  } finally {
                    setBusy(false);
                  }
                })();
              }}
            >
              <fieldset disabled={busy}>
                <legend>Project metadata</legend>
                <label>
                  Project code
                  <input
                    name="code"
                    defaultValue={project.code}
                    required
                    pattern="[A-Z][A-Z0-9]{1,9}"
                    maxLength={10}
                  />
                </label>
                <label>
                  Project name
                  <input name="name" defaultValue={project.name} required maxLength={120} />
                </label>
                <label>
                  Project description
                  <textarea
                    name="description"
                    defaultValue={project.description ?? ""}
                    maxLength={10000}
                  />
                </label>
                <label>
                  Project visibility
                  <select name="visibility" defaultValue={project.visibility}>
                    <option value="public">Public: workspace members</option>
                    <option value="restricted">Restricted: direct members</option>
                  </select>
                </label>
                <button type="submit">Save project settings</button>
              </fieldset>
            </form>
          )}
          {can(project, "projects.archive") && (
            <button
              type="button"
              className="secondary"
              disabled={busy}
              onClick={() => void lifecycle(project.archivedAt ? "unarchive" : "archive")}
            >
              {project.archivedAt ? "Unarchive project" : "Archive project"}
            </button>
          )}
          {can(project, "projects.delete") && (
            <details>
              <summary>Delete project</summary>
              <p>
                This hides the project and retains its test assets and history. An administrator can
                restore it from Deleted projects.
              </p>
              <button
                type="button"
                disabled={busy}
                onClick={() => void sensitive.run(() => lifecycle("delete"))}
              >
                Confirm project deletion
              </button>
            </details>
          )}
          <FormError message={error} />
          {sensitive.prompt}
        </section>
      )}
    </>
  );
}

function field(data: FormData, name: string): string {
  const value = data.get(name);
  return typeof value === "string" ? value : "";
}
