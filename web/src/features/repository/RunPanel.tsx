import { Runner } from "./Runner";
import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { problemCode } from "../../api/client";
import { FormError } from "../../components/TextField";
import type { components } from "../../generated/api";
import { can, ifMatch, type Project } from "../admin/workspace";
import { useAuth } from "../auth/AuthContext";
import type { RepositoryPath } from "./repository";

type Models = components["schemas"];
type Run = Models["RunDetail"];
type Template = Models["RunTemplate"];
type Person = Models["RunAssignee"];
const base = "/api/v1/workspaces/{workspaceId}/projects/{projectId}" as const;
const runsPath = `${base}/runs` as const;
const detailPath = `${runsPath}/{runId}` as const;

function usePages<T>(
  path: RepositoryPath,
  key: string,
  load: (cursor?: string) => Promise<{ data?: { items: T[]; nextCursor: string | null } }>,
  enabled = true,
) {
  const query = useInfiniteQuery({
    queryKey: ["planning", path, key],
    enabled,
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last: { items: T[]; nextCursor: string | null }) =>
      last.nextCursor ?? undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await load(pageParam);
      if (!data) throw new Error("List unavailable");
      return data;
    },
  });
  return {
    items: query.data?.pages.flatMap((p) => p.items) ?? [],
    status: !enabled ? null : query.isPending ? (
      <p role="status">Loading {key}…</p>
    ) : query.isError ? (
      <p role="alert">
        Could not load {key}. <button onClick={() => void query.refetch()}>Retry</button>
      </p>
    ) : query.hasNextPage ? (
      <button
        className="secondary"
        disabled={query.isFetchingNextPage}
        onClick={() => void query.fetchNextPage()}
      >
        More {key}
      </button>
    ) : null,
  };
}

function message(error: unknown) {
  switch (problemCode(error)) {
    case "version_mismatch":
      return "This item changed. Reopen it before trying again.";
    case "not_found":
      return "A selected item is unavailable. Check the plan and case selection.";
    case "invalid_input":
      return "Check the name, selection and assignee.";
    case "forbidden":
      return "You no longer have permission for this action.";
    case "state_conflict":
      return "This run or project no longer allows that change.";
    default:
      return "Could not save changes. Check the list before retrying.";
  }
}

export default function RunPanel({ path, project }: { path: RepositoryPath; project: Project }) {
  const { client, session } = useAuth();
  const queries = useQueryClient();
  const writable = !project.archivedAt;
  const creating = writable && can(project, "runs.create");
  const assigning = writable && can(project, "runs.assign");
  const [name, setName] = useState("");
  const [planName, setPlanName] = useState("");
  const [envName, setEnvName] = useState("");
  const [plan, setPlan] = useState<Template>();
  const [environment, setEnvironment] = useState<Template>();
  const [selection, setSelection] = useState<string[]>([]);
  const [assignee, setAssignee] = useState("");
  const [runId, setRunId] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const params = (cursor?: string) => ({ params: { path, query: { cursor, limit: 50 } } });
  const runs = usePages<Models["RunSummary"]>(path, "runs", (cursor) =>
    client.GET(runsPath, params(cursor)),
  );
  const plans = usePages<Template>(path, "plans", (cursor) =>
    client.GET(`${base}/plans`, params(cursor)),
  );
  const environments = usePages<Template>(path, "environments", (cursor) =>
    client.GET(`${base}/environments`, params(cursor)),
  );
  const members = usePages<Person>(
    path,
    "assignees",
    (cursor) => client.GET(`${base}/run-assignees`, params(cursor)),
    assigning,
  );
  const cases = usePages<Models["TestCase"]>(
    path,
    "cases",
    (cursor) => client.GET(`${base}/test-cases`, params(cursor)),
    creating,
  );
  const detail = useQuery({
    queryKey: ["run", path, runId],
    enabled: !!runId,
    queryFn: async () => {
      const { data } = await client.GET(detailPath, { params: { path: { ...path, runId } } });
      if (!data) throw new Error("Run unavailable");
      return data;
    },
  });
  const save = async (operation: () => Promise<void>) => {
    setBusy(true);
    setError(undefined);
    try {
      await operation();
    } catch (e) {
      setError(e instanceof Error && !(e instanceof TypeError) ? e.message : message(e));
    } finally {
      await queries.invalidateQueries({ queryKey: ["planning", path] });
      setBusy(false);
    }
  };
  const show = (run: Run) => {
    queries.setQueryData(["run", path, run.id], run);
    setRunId(run.id);
  };
  const create = async (mode: "express" | "configured") => {
    const body: Models["RunInput"] = {
      name: name.trim() || (mode === "express" ? "Express run" : ""),
      mode,
      assigneeId: assignee || undefined,
    };
    if (
      mode === "configured" &&
      plan &&
      plan.caseIds.length === selection.length &&
      selection.every((id, i) => plan.caseIds[i] === id)
    )
      body.planId = plan.id;
    else body.caseIds = selection;
    if (mode === "configured" && environment) body.environmentId = environment.id;
    const { data, error } = await client.POST(runsPath, { params: { path }, body });
    if (!data) throw new Error(message(error));
    show(data);
    setName("");
  };
  const savePlan = async (update: boolean) => {
    const body = { name: planName, caseIds: selection };
    const result =
      update && plan
        ? await client.PUT(`${base}/plans/{planId}`, {
            params: {
              path: { ...path, planId: plan.id },
              header: { "If-Match": ifMatch(plan.version) },
            },
            body,
          })
        : await client.POST(`${base}/plans`, { params: { path }, body });
    if (!result.data) throw new Error(message(result.error));
    setPlan(result.data);
    setPlanName(result.data.name);
  };
  const saveEnvironment = async (update: boolean) => {
    const body = { name: envName };
    const result =
      update && environment
        ? await client.PUT(`${base}/environments/{environmentId}`, {
            params: {
              path: { ...path, environmentId: environment.id },
              header: { "If-Match": ifMatch(environment.version) },
            },
            body,
          })
        : await client.POST(`${base}/environments`, { params: { path }, body });
    if (!result.data) throw new Error(message(result.error));
    setEnvironment(result.data);
    setEnvName(result.data.name);
  };
  const removeTemplate = async (kind: "plan" | "environment", item: Template) => {
    const header = { "If-Match": ifMatch(item.version) };
    const result =
      kind === "plan"
        ? await client.DELETE(`${base}/plans/{planId}`, {
            params: { path: { ...path, planId: item.id }, header },
          })
        : await client.DELETE(`${base}/environments/{environmentId}`, {
            params: { path: { ...path, environmentId: item.id }, header },
          });
    if (!result.response.ok) throw new Error(message(result.error));
    if (kind === "plan") {
      setPlan(undefined);
      setPlanName("");
    } else {
      setEnvironment(undefined);
      setEnvName("");
    }
  };
  const change = async (run: Run, action: string, assignment?: Models["RunAssignment"]) => {
    const params = {
      path: { ...path, runId: run.id },
      header: { "If-Match": ifMatch(run.version) },
    };
    if (action === "delete") {
      const result = await client.DELETE(detailPath, { params });
      if (!result.response.ok) throw new Error(message(result.error));
      setRunId("");
      return;
    }
    const result = assignment
      ? await client.PUT(`${detailPath}/assignment`, { params, body: assignment })
      : await client.POST(`${detailPath}/transition`, {
          params,
          body: { state: action as Run["state"] },
        });
    if (!result.data) {
      await detail.refetch();
      throw new Error(message(result.error));
    }
    show(result.data);
  };
  const labels = new Map(cases.items.map((c) => [c.id, c.displayId + " " + c.content.title]));
  const select = (ids: string[]) => setSelection(ids);
  const canEdit = (item: Template) =>
    can(project, "plans.update") &&
    (item.createdBy === session?.user.id || can(project, "plans.delete"));
  const reorder = (index: number, offset: number) => {
    const ids = selection.slice();
    const [id] = ids.splice(index, 1);
    if (!id) return;
    ids.splice(index + offset, 0, id);
    select(ids);
  };
  const memberOptions = members.items.map((m) => (
    <option key={m.id} value={m.id}>
      {m.displayName}
    </option>
  ));
  return (
    <section className="panel run-panel" aria-label="Test runs">
      <h3>Test runs</h3>
      <FormError message={error} />
      <fieldset disabled={busy}>
        <legend>Plans and environments</legend>
        <label>
          Saved plan
          <select
            value={plan?.id ?? ""}
            onChange={(e) => {
              const item = plans.items.find((p) => p.id === e.target.value);
              setPlan(item);
              setPlanName(item?.name ?? "");
              setSelection(item?.caseIds ?? []);
            }}
          >
            <option value="">Manual selection</option>
            {plans.items.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
        {plans.status}
        {creating && (
          <>
            <details open>
              <summary>Choose cases ({selection.length}/100)</summary>
              <ul className="plain">
                {cases.items.map((c) => (
                  <li key={c.id}>
                    <label className="field-inline">
                      <input
                        type="checkbox"
                        aria-label={"Select " + labels.get(c.id)}
                        checked={selection.includes(c.id)}
                        disabled={selection.length >= 100 && !selection.includes(c.id)}
                        onChange={(e) =>
                          select(
                            e.target.checked
                              ? [...selection, c.id]
                              : selection.filter((id) => id !== c.id),
                          )
                        }
                      />
                      {labels.get(c.id)}
                    </label>
                  </li>
                ))}
              </ul>
              {cases.status}
              {!cases.status && !cases.items.length && (
                <p>Create a case in the repository first.</p>
              )}
            </details>
          </>
        )}
        <ol>
          {selection.map((id, i) => (
            <li key={id}>
              {labels.get(id) ?? id}
              {creating && (
                <div className="actions">
                  <button
                    className="secondary"
                    aria-label={"Move case " + (i + 1) + " up"}
                    disabled={!i}
                    onClick={() => reorder(i, -1)}
                  >
                    Up
                  </button>
                  <button
                    className="secondary"
                    aria-label={"Move case " + (i + 1) + " down"}
                    disabled={i === selection.length - 1}
                    onClick={() => reorder(i, 1)}
                  >
                    Down
                  </button>
                  <button
                    className="secondary"
                    onClick={() => select(selection.filter((x) => x !== id))}
                  >
                    Remove
                  </button>
                </div>
              )}
            </li>
          ))}
        </ol>
        {creating && can(project, "plans.create") && (
          <>
            <label>
              Plan name
              <input
                maxLength={200}
                value={planName}
                onChange={(e) => setPlanName(e.target.value)}
              />
            </label>
            <div className="actions">
              <button
                disabled={!selection.length || !planName.trim()}
                onClick={() => void save(() => savePlan(false))}
              >
                Save plan
              </button>
              {plan && canEdit(plan) && (
                <button onClick={() => void save(() => savePlan(true))}>Update plan</button>
              )}
              {plan && can(project, "plans.delete") && (
                <button
                  className="secondary"
                  onClick={() => void save(() => removeTemplate("plan", plan))}
                >
                  Delete plan
                </button>
              )}
            </div>
          </>
        )}
        <label htmlFor="run-environment">Environment</label>
        <select
          id="run-environment"
          value={environment?.id ?? ""}
          onChange={(e) => {
            const item = environments.items.find((p) => p.id === e.target.value);
            setEnvironment(item);
            setEnvName(item?.name ?? "");
          }}
        >
          <option value="">None</option>
          {environments.items.map((p) => (
            <option key={p.id} value={p.id}>
              {p.name}
            </option>
          ))}
        </select>
        {environments.status}
        {creating && can(project, "plans.create") && (
          <>
            <label>
              Environment name
              <input maxLength={200} value={envName} onChange={(e) => setEnvName(e.target.value)} />
            </label>
            <div className="actions">
              <button
                disabled={!envName.trim()}
                onClick={() => void save(() => saveEnvironment(false))}
              >
                Save environment
              </button>
              {environment && canEdit(environment) && (
                <button onClick={() => void save(() => saveEnvironment(true))}>
                  Rename environment
                </button>
              )}
              {environment && can(project, "plans.delete") && (
                <button
                  className="secondary"
                  onClick={() => void save(() => removeTemplate("environment", environment))}
                >
                  Delete environment
                </button>
              )}
            </div>
          </>
        )}
      </fieldset>
      {creating && (
        <fieldset disabled={busy}>
          <legend>New run</legend>
          <label>
            Run name
            <input maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
          </label>
          {assigning && (
            <label>
              Assign all cases
              <select value={assignee} onChange={(e) => setAssignee(e.target.value)}>
                <option value="">Unassigned</option>
                {memberOptions}
              </select>
            </label>
          )}
          {members.status}
          <div className="actions">
            <button
              disabled={!selection.length || !!environment}
              onClick={() => void save(() => create("express"))}
            >
              Start express run
            </button>
            <button
              disabled={!selection.length || !name.trim()}
              onClick={() => void save(() => create("configured"))}
            >
              Create configured run
            </button>
          </div>
        </fieldset>
      )}
      <h4>Run history</h4>
      {runs.status}
      {!runs.status && !runs.items.length && <p>No runs yet.</p>}
      <ul className="plain">
        {runs.items.map((r) => (
          <li key={r.id}>
            <button
              className="secondary"
              aria-label={"Open run " + r.name}
              onClick={() => setRunId(r.id)}
            >
              {r.name}
            </button>{" "}
            · {r.state} · {new Date(r.createdAt).toLocaleString()}
          </li>
        ))}
      </ul>
      {runId &&
        (detail.isPending ? (
          <p role="status">Loading snapshot…</p>
        ) : detail.isError ? (
          <p role="alert">
            Run unavailable. <button onClick={() => void detail.refetch()}>Retry</button>
          </p>
        ) : (
          <RunSnapshot
            key={runId}
            path={path}
            run={detail.data}
            members={members.items}
            busy={busy}
            onChange={(action, assignment) =>
              void save(() => change(detail.data, action, assignment))
            }
          />
        ))}
    </section>
  );
}

function RunSnapshot({
  path,
  run,
  members,
  busy,
  onChange,
}: {
  path: RepositoryPath;
  run: Run;
  members: Person[];
  busy: boolean;
  onChange: (action: string, assignment?: Models["RunAssignment"]) => void;
}) {
  const { session } = useAuth();
  const [expanded, setExpanded] = useState<string[]>([]);
  const labels: Record<string, string> = {
    active: run.state === "paused" ? "Resume run" : "Start run",
    paused: "Pause run",
    completed: "Complete run",
    aborted: "Abort run",
    delete: "Delete run",
  };
  return (
    <fieldset disabled={busy}>
      <legend>{run.name}</legend>
      <p role="status">
        {run.state} · {run.mode}
        {run.environmentName && " · " + run.environmentName}
      </p>
      <div className="actions">
        {run.actions
          .filter((action) => action !== "assign")
          .map((action) => (
            <button key={action} className="secondary" onClick={() => onChange(action)}>
              {labels[action]}
            </button>
          ))}
      </div>
      <p role="status">
        {run.progress.executed} of {run.cases.length} executed ·{" "}
        {(run.progress.basisPoints / 100).toFixed(1)}% · {run.progress.durationMs.toLocaleString()}{" "}
        ms
      </p>
      <progress value={run.progress.executed} max={run.cases.length} aria-label="Run progress" />
      <ol>
        {run.cases.map((item) => {
          const person = members.find((m) => m.id === item.assigneeId);
          const user =
            item.assigneeId === session?.user.id ? session?.user.displayName : person?.displayName;
          return (
            <li key={item.caseId}>
              <p>
                {item.current.status} · {item.current.sequence} attempts
              </p>
              <details
                onToggle={(e) => {
                  const open = e.currentTarget.open;
                  setExpanded((ids) =>
                    open ? [...ids, item.caseId] : ids.filter((id) => id !== item.caseId),
                  );
                }}
              >
                <summary>
                  {item.displayId} · v{item.version} · {item.content.title}
                </summary>
                <p>{item.content.description}</p>
                {item.content.preconditions && <p>Preconditions: {item.content.preconditions}</p>}
                <ol>
                  {item.content.steps.map((step, index) => (
                    <li key={index}>
                      <p>{step.action}</p>
                      {step.data && <p>{step.data}</p>}
                      <p>{step.expectedResult}</p>
                    </li>
                  ))}
                </ol>
                {expanded.includes(item.caseId) && (
                  <Runner path={path} runId={run.id} item={item} state={run.state} />
                )}
              </details>
              <p>{item.assigneeId ? "Assigned to " + (user ?? item.assigneeId) : "Unassigned"}</p>
              {run.actions.includes("assign") && (
                <label>
                  Reassign {item.displayId}
                  <select
                    value={item.assigneeId ?? ""}
                    onChange={(e) =>
                      onChange("assign", {
                        caseId: item.caseId,
                        assigneeId: e.target.value || null,
                      })
                    }
                  >
                    <option value="">Unassigned</option>
                    {item.assigneeId && !person && (
                      <option value={item.assigneeId}>{user ?? item.assigneeId}</option>
                    )}
                    {members.map((m) => (
                      <option key={m.id} value={m.id}>
                        {m.displayName}
                      </option>
                    ))}
                  </select>
                </label>
              )}
            </li>
          );
        })}
      </ol>
    </fieldset>
  );
}
