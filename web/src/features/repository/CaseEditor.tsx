import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { useFieldArray, useForm } from "react-hook-form";
import { FormError } from "../../components/TextField";
import type { components } from "../../generated/api";
import { useAuth } from "../auth/AuthContext";
import { ifMatch } from "../admin/workspace";
import { AttachmentPanel, HistoricalAttachments } from "../attachments/AttachmentPanel";
import { repositoryMessage, type RepositoryPath, type Suite, type TestCase } from "./repository";

type Content = components["schemas"]["CaseContent"];
type Revision = components["schemas"]["CaseRevision"];
type Props = {
  path: RepositoryPath;
  initial?: TestCase;
  suiteId?: string;
  suites: Suite[];
  writable: boolean;
  onSaved: (c: TestCase | undefined) => Promise<void>;
  onClose: () => void;
};
const blank: Content = {
  schemaVersion: 1,
  title: "",
  description: "",
  preconditions: "",
  status: "draft",
  priority: "normal",
  severity: "major",
  type: "functional",
  tags: [],
  steps: [{ action: "", data: "", expectedResult: "" }],
};

export function CaseEditor({ path, initial, suiteId, suites, writable, onSaved, onClose }: Props) {
  const { client } = useAuth();
  const form = useForm<Content>({ defaultValues: initial?.content ?? blank });
  useEffect(() => {
    form.setFocus("title");
  }, [form]);
  const steps = useFieldArray({ control: form.control, name: "steps" });
  const [suite, setSuite] = useState(initial?.suiteId ?? suiteId ?? "");
  const [position, setPosition] = useState(initial?.position ?? 0);
  const [tags, setTags] = useState(initial?.content.tags.join(", ") ?? "");
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [history, setHistory] = useState(false);
  const readOnly =
    !writable ||
    !!initial?.deletedAt ||
    (!!initial && !initial.permissions.includes("repository.update"));
  const save = form.handleSubmit(async (content) => {
    setError(undefined);
    setBusy(true);
    try {
      const body = {
        suiteId: suite || null,
        position,
        content: {
          ...content,
          tags: tags
            .split(",")
            .map((t) => t.trim())
            .filter(Boolean),
        },
      };
      const result = initial
        ? await client.PUT(
            "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}",
            {
              params: {
                path: { ...path, caseId: initial.id },
                header: { "If-Match": ifMatch(initial.version) },
              },
              body,
            },
          )
        : await client.POST("/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases", {
            params: { path },
            body,
          });
      if (!result.data) {
        setError(repositoryMessage(result.error));
        return;
      }
      await onSaved(result.data);
    } catch {
      setError("The service is unavailable. Try again.");
    } finally {
      setBusy(false);
    }
  });
  const change = async (action: "delete" | "restore", revision?: Revision) => {
    if (!initial) return;
    setError(undefined);
    setBusy(true);
    try {
      const params = {
        path: { ...path, caseId: initial.id },
        header: { "If-Match": ifMatch(initial.version) },
      };
      if (action === "delete") {
        const result = await client.DELETE(
          "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}",
          { params },
        );
        if (!result.response.ok) {
          setError(repositoryMessage(result.error));
          return;
        }
        await onSaved(undefined);
      } else {
        const result = revision
          ? await client.POST(
              "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/revisions/{revisionId}/restore",
              { params: { ...params, path: { ...params.path, revisionId: revision.id } } },
            )
          : await client.POST(
              "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/restore",
              { params },
            );
        if (!result.data) {
          setError(repositoryMessage(result.error));
          return;
        }
        await onSaved(result.data);
      }
    } catch {
      setError("The service is unavailable. Try again.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <section aria-labelledby="case-editor-title" className="panel">
      <h3 id="case-editor-title">{initial ? <span>{initial.displayId}</span> : "New test case"}</h3>
      {initial && (
        <p>
          Version {initial.version}
          {initial.deletedAt ? " · Deleted" : ""}
        </p>
      )}
      <p>
        Plain text. Drafts may have unfinished steps; ready cases need an action and expected result
        in every step.
      </p>
      <form onSubmit={(e) => void save(e)}>
        <fieldset disabled={busy || readOnly}>
          <legend>Case content</legend>
          <label>
            Case title
            <input required maxLength={200} {...form.register("title")} />
          </label>
          <label>
            Suite
            <select value={suite} onChange={(e) => setSuite(e.target.value)}>
              <option value="">Project root</option>
              {suites
                .filter((s) => !s.deletedAt)
                .map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.name}
                  </option>
                ))}
              {suite && !suites.some((s) => s.id === suite) && (
                <option value={suite}>Current suite</option>
              )}
            </select>
          </label>
          <label>
            Case position
            <input
              type="number"
              min={0}
              max={2147483647}
              required
              value={position}
              onChange={(e) => setPosition(e.target.valueAsNumber)}
            />
          </label>
          <label>
            Description
            <textarea rows={3} maxLength={10000} {...form.register("description")} />
          </label>
          <label>
            Preconditions
            <textarea rows={3} maxLength={10000} {...form.register("preconditions")} />
          </label>
          <label>
            Status
            <select {...form.register("status")}>
              <option value="draft">Draft</option>
              <option value="ready">Ready</option>
              <option value="deprecated">Deprecated</option>
            </select>
          </label>
          <label>
            Priority
            <select {...form.register("priority")}>
              <option value="low">Low</option>
              <option value="normal">Normal</option>
              <option value="high">High</option>
            </select>
          </label>
          <label>
            Severity
            <select {...form.register("severity")}>
              <option value="trivial">Trivial</option>
              <option value="minor">Minor</option>
              <option value="major">Major</option>
              <option value="critical">Critical</option>
              <option value="blocker">Blocker</option>
            </select>
          </label>
          <label>
            Type
            <select {...form.register("type")}>
              <option value="functional">Functional</option>
              <option value="regression">Regression</option>
              <option value="smoke">Smoke</option>
              <option value="other">Other</option>
            </select>
          </label>
          <label>
            Tags
            <input value={tags} maxLength={1039} onChange={(e) => setTags(e.target.value)} />
          </label>
          <p>Up to 20 comma-separated tags, at most 50 characters each.</p>
          {steps.fields.map((step, i) => (
            <fieldset key={step.id}>
              <legend>Step {i + 1}</legend>
              <label>
                Action {i + 1}
                <textarea rows={2} maxLength={10000} {...form.register(`steps.${i}.action`)} />
              </label>
              <label>
                Data {i + 1}
                <textarea rows={2} maxLength={10000} {...form.register(`steps.${i}.data`)} />
              </label>
              <label>
                Expected result {i + 1}
                <textarea
                  rows={2}
                  maxLength={10000}
                  {...form.register(`steps.${i}.expectedResult`)}
                />
              </label>
              <button
                type="button"
                className="secondary"
                disabled={i === 0}
                onClick={() => steps.move(i, i - 1)}
              >
                Move step {i + 1} up
              </button>
              <button
                type="button"
                className="secondary"
                disabled={i === steps.fields.length - 1}
                onClick={() => steps.move(i, i + 1)}
              >
                Move step {i + 1} down
              </button>
              <button
                type="button"
                className="secondary"
                disabled={steps.fields.length === 1}
                onClick={() => steps.remove(i)}
              >
                Remove step {i + 1}
              </button>
            </fieldset>
          ))}
          <button
            type="button"
            className="secondary"
            disabled={steps.fields.length >= 200}
            onClick={() => steps.append({ action: "", data: "", expectedResult: "" })}
          >
            Add step
          </button>
          {!readOnly && <button type="submit">Save case</button>}
        </fieldset>
      </form>
      <FormError message={error} />
      <div className="actions">
        {initial && (
          <button type="button" className="secondary" onClick={() => setHistory(!history)}>
            {history ? "Close history" : "History"}
          </button>
        )}
        {initial &&
          writable &&
          !initial.deletedAt &&
          initial.permissions.includes("repository.delete") && (
            <button
              type="button"
              disabled={busy}
              className="secondary"
              onClick={() => void change("delete")}
            >
              Delete case
            </button>
          )}
        {initial &&
          writable &&
          initial.deletedAt &&
          initial.permissions.includes("repository.restore") && (
            <button type="button" disabled={busy} onClick={() => void change("restore")}>
              Restore case
            </button>
          )}
        {initial && (
          <button
            type="button"
            className="secondary"
            disabled={busy}
            onClick={() => {
              void (async () => {
                try {
                  const { data, error } = await client.GET(
                    "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}",
                    { params: { path: { ...path, caseId: initial.id } } },
                  );
                  if (!data) {
                    setError(repositoryMessage(error));
                    return;
                  }
                  await onSaved(data);
                } catch {
                  setError("The service is unavailable. Try again.");
                }
              })();
            }}
          >
            Reload case and discard edits
          </button>
        )}
        <button type="button" className="secondary" disabled={busy} onClick={onClose}>
          Close case
        </button>
      </div>
      {initial && (
        <AttachmentPanel
          path={path}
          caseId={initial.id}
          currentVersion={initial.version}
          canEdit={!readOnly}
          editable={
            !readOnly &&
            !busy &&
            !form.formState.isDirty &&
            tags === initial.content.tags.join(", ") &&
            suite === (initial.suiteId ?? "") &&
            position === initial.position
          }
          onChanged={async () => {
            const { data, error } = await client.GET(
              "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}",
              { params: { path: { ...path, caseId: initial.id } } },
            );
            if (!data) {
              setError(repositoryMessage(error));
              return;
            }
            await onSaved(data);
          }}
        />
      )}
      {history && initial && (
        <RevisionHistory
          path={path}
          current={initial}
          writable={writable}
          busy={busy}
          onRestore={(r) => void change("restore", r)}
        />
      )}
    </section>
  );
}

function RevisionHistory({
  path,
  current,
  writable,
  busy,
  onRestore,
}: {
  path: RepositoryPath;
  current: TestCase;
  writable: boolean;
  busy: boolean;
  onRestore: (r: Revision) => void;
}) {
  const { client } = useAuth();
  const history = useInfiniteQuery({
    queryKey: ["revisions", path, current.id, current.version],
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last: components["schemas"]["CaseRevisionList"]) =>
      last.nextCursor ?? undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/revisions",
        { params: { path: { ...path, caseId: current.id }, query: { cursor: pageParam } } },
      );
      if (!data) throw new Error("history unavailable");
      return data;
    },
  });
  return (
    <section aria-labelledby="revision-history-title">
      <h4 id="revision-history-title">Revision history</h4>
      {history.isPending ? (
        <p role="status">Loading history…</p>
      ) : history.isError ? (
        <p role="alert">History could not be loaded.</p>
      ) : (
        <>
          {history.data.pages
            .flatMap((p) => p.items)
            .sort((a, b) => b.version - a.version)
            .map((r) => (
              <article key={r.id}>
                <h5>
                  Version {r.version} · {r.change}
                </h5>
                <p>{new Date(r.createdAt).toLocaleString()}</p>
                <details>
                  <summary>{r.content.title}</summary>
                  <div style={{ whiteSpace: "pre-wrap" }}>
                    <p>{r.content.description}</p>
                    <p>{r.content.preconditions}</p>
                    <p>
                      {r.content.status} · {r.content.priority} · {r.content.severity} ·{" "}
                      {r.content.type}
                    </p>
                    <p>{r.content.tags.join(", ")}</p>
                    <ol>
                      {r.content.steps.map((s, i) => (
                        <li key={i}>
                          <p>{s.action}</p>
                          <p>{s.data}</p>
                          <p>{s.expectedResult}</p>
                        </li>
                      ))}
                    </ol>
                  </div>
                </details>
                <HistoricalAttachments
                  path={path}
                  caseId={current.id}
                  currentVersion={current.version}
                  version={r.version}
                />
                {writable &&
                  !current.deletedAt &&
                  current.permissions.includes("repository.restore") &&
                  r.version !== current.version && (
                    <button
                      type="button"
                      className="secondary"
                      disabled={busy}
                      onClick={() => onRestore(r)}
                    >
                      Restore version {r.version}
                    </button>
                  )}
              </article>
            ))}
          {history.hasNextPage && (
            <button
              type="button"
              disabled={history.isFetchingNextPage}
              onClick={() => void history.fetchNextPage()}
            >
              Show more revisions
            </button>
          )}
        </>
      )}
    </section>
  );
}
