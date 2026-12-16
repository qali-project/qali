import { useSearchParams } from "react-router";
import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { problemCode } from "../../api/client";
import type { components } from "../../generated/api";
import { useSensitive } from "../admin/StepUp";
import { can, type Project } from "../admin/workspace";
import { useAuth } from "../auth/AuthContext";
import type { RepositoryPath } from "./repository";
import { usePages } from "./usePages";

type Models = components["schemas"];
type Credential = Models["CiCredential"];
const root = "/api/v1/workspaces/{workspaceId}/projects/{projectId}" as const;
const credentials = `${root}/ci-credentials` as const;
const runs = `${root}/automation-runs` as const;

export function AutomationPanel({ path, project }: { path: RepositoryPath; project: Project }) {
  const [params] = useSearchParams();
  const target = params.get("automationRun") ?? "";
  const initial = /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(target) ? target : "";
  const [open, setOpen] = useState(!!initial);
  return (
    <>
      <button className="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>
        Automation
      </button>
      {open && (
        <section aria-label="Automation">
          {can(project, "credentials.manage_ci") && !project.archivedAt && (
            <Credentials path={path} />
          )}
          {can(project, "results.read") && <RunList path={path} initial={initial} />}
        </section>
      )}
    </>
  );
}

function Credentials({ path }: { path: RepositoryPath }) {
  const { client } = useAuth();
  const [name, setName] = useState("");
  const [days, setDays] = useState("90");
  const [scopes, setScopes] = useState([
    "runs:create",
    "results:submit",
    "artifacts:upload",
    "runs:complete",
  ]);
  const [action, setAction] = useState<{ item: Credential; rotate: boolean }>();
  const [token, setToken] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const { prompt, run } = useSensitive(setError);
  const list = useQuery({
    queryKey: ["ci-credentials", path],
    retry: false,
    queryFn: async () => {
      const { data, error } = await client.GET(credentials, { params: { path } });
      if (!data) throw new Error(problemCode(error) ?? "unavailable");
      return data.items;
    },
  });
  const save = () =>
    run(async () => {
      setBusy(true);
      try {
        if (action && !action.rotate) {
          const { error } = await client.DELETE(`${credentials}/{credentialId}`, {
            params: { path: { ...path, credentialId: action.item.id } },
          });
          if (error) return problemCode(error) ?? "unavailable";
        } else {
          const { data, error } = action
            ? await client.POST(`${credentials}/{credentialId}/rotate`, {
                params: { path: { ...path, credentialId: action.item.id } },
              })
            : await client.POST(credentials, {
                params: { path },
                body: { name: name.trim(), days: Number(days), scopes },
              });
          if (!data) return problemCode(error) ?? "unavailable";
          // Keep the one-time value out of persistent storage and query caches.
          setToken(data.token);
          setName("");
        }
        setAction(undefined);
        await list.refetch();
      } catch {
        return "unavailable";
      } finally {
        setBusy(false);
      }
    });
  return (
    <>
      <h4>CI credentials</h4>
      {prompt}
      {error && <p role="alert">{error}</p>}
      {token ? (
        <fieldset>
          <legend>Save this token now</legend>
          <p>Store it in your CI secret manager. It cannot be displayed again.</p>
          <label>
            One-time CI token
            <input readOnly autoComplete="off" value={token} onFocus={(e) => e.target.select()} />
          </label>
          <button onClick={() => setToken(undefined)}>Hide token</button>
        </fieldset>
      ) : list.isPending ? (
        <p role="status">Loading credentials…</p>
      ) : list.isError ? (
        <p role="alert">
          Verify access to manage credentials.{" "}
          <button onClick={() => void run(async () => (await list.refetch()).error?.message)}>
            Verify access
          </button>
        </p>
      ) : (
        <fieldset disabled={busy || !!prompt}>
          <legend>Project access</legend>
          {action ? (
            <>
              <p>
                {action.rotate ? "Replace" : "Revoke"} {action.item.name}? The current token will
                stop working immediately.
              </p>
              <div className="actions">
                <button onClick={() => void save()}>
                  {action.rotate ? "Confirm rotation" : "Confirm revocation"}
                </button>
                <button className="secondary" onClick={() => setAction(undefined)}>
                  Cancel
                </button>
              </div>
            </>
          ) : (
            <>
              <label>
                Credential name
                <input maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
              </label>
              <label>
                Lifetime in days
                <input
                  type="number"
                  min={1}
                  max={365}
                  value={days}
                  onChange={(e) => setDays(e.target.value)}
                />
              </label>
              <fieldset>
                <legend>Allowed operations</legend>
                {["runs:create", "results:submit", "artifacts:upload", "runs:complete"].map(
                  (scope) => (
                    <label className="field-inline" key={scope}>
                      <input
                        type="checkbox"
                        checked={scopes.includes(scope)}
                        onChange={(e) =>
                          setScopes(
                            e.target.checked
                              ? [...scopes, scope]
                              : scopes.filter((s) => s !== scope),
                          )
                        }
                      />
                      {scope}
                    </label>
                  ),
                )}
              </fieldset>
              <button
                disabled={
                  !name.trim() ||
                  !scopes.length ||
                  !Number.isInteger(+days) ||
                  +days < 1 ||
                  +days > 365
                }
                onClick={() => void save()}
              >
                Issue CI token
              </button>
              {!list.data.length && <p>No active CI credentials.</p>}
              {list.data.map((item) => (
                <div key={item.id}>
                  <strong>{item.name}</strong> · expires {new Date(item.expiresAt).toLocaleString()}
                  <p>{item.scopes.join(", ")}</p>
                  <div className="actions">
                    <button className="secondary" onClick={() => setAction({ item, rotate: true })}>
                      Rotate {item.name}
                    </button>
                    <button
                      className="secondary"
                      onClick={() => setAction({ item, rotate: false })}
                    >
                      Revoke {item.name}
                    </button>
                  </div>
                </div>
              ))}
            </>
          )}
        </fieldset>
      )}
    </>
  );
}

function RunList({ path, initial }: { path: RepositoryPath; initial: string }) {
  const { client } = useAuth();
  const [runId, setRunId] = useState(initial);
  const list = usePages<Models["AutomationRun"]>(path, "automation runs", (cursor) =>
    client.GET(runs, { params: { path, query: { cursor, limit: 50 } } }),
  );
  return (
    <>
      <h4>Automation runs</h4>
      {list.status}
      {!list.status && !list.items.length && <p>No automation runs yet.</p>}
      {list.items.map((r) => (
        <p key={r.id}>
          <button
            className="secondary"
            aria-pressed={runId === r.id}
            onClick={() => setRunId(r.id)}
          >
            {r.name}
          </button>{" "}
          · {r.completedAt ? "Completed" : "Active"} · {new Date(r.heartbeatAt).toLocaleString()} ·{" "}
          {r.resultCount} results · {r.unmatched} unmatched
        </p>
      ))}
      {runId && <Results key={runId} path={path} runId={runId} />}
    </>
  );
}

function Results({ path, runId }: { path: RepositoryPath; runId: string }) {
  const { client } = useAuth();
  const [failed, setFailed] = useState(false);
  const results = usePages<Models["AutomationResult"]>(
    path,
    "automation results " + runId,
    (cursor) =>
      client.GET(`${runs}/{runId}/results`, {
        params: { path: { ...path, runId }, query: { cursor, limit: 100 } },
      }),
  );
  const download = async (resultId: string) => {
    setFailed(false);
    try {
      const { data } = await client.GET(`${root}/automation-results/{resultId}/artifact`, {
        params: { path: { ...path, resultId } },
        parseAs: "blob",
      });
      if (!data) return setFailed(true);
      const link = document.createElement("a");
      link.href = URL.createObjectURL(data);
      link.download = "artifact-" + resultId;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    } catch {
      setFailed(true);
    }
  };
  return (
    <fieldset>
      <legend>Automation results</legend>
      {results.status}
      {failed && <p role="alert">Could not download the artifact.</p>}
      {!results.status && !results.items.length && <p>No results yet.</p>}
      {results.items.map((r) => (
        <p key={r.id}>
          #{r.sequence} {r.name} · {r.status} {r.failureKind} · {r.durationMs.toLocaleString()} ms ·{" "}
          {r.caseId ? `${r.caseId} v${r.version}` : "Unmatched"}
          {r.hasArtifact && (
            <button className="secondary" onClick={() => void download(r.id)}>
              Download artifact
            </button>
          )}
        </p>
      ))}
    </fieldset>
  );
}
