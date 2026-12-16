import { useInfiniteQuery, useQuery, useQueryClient } from "@tanstack/react-query";
import { lazy, Suspense, useState } from "react";
import { Link, useParams, useSearchParams } from "react-router";
import { usePageTitle } from "../../app/title";
import { FormError } from "../../components/TextField";
import type { components } from "../../generated/api";
import { useAuth } from "../auth/AuthContext";
import { WorkspaceState } from "../admin/NotPermitted";
import { can, ifMatch, inWorkspace, useWorkspace, type Project } from "../admin/workspace";
import { Reports } from "./Reports";
import { CaseEditor } from "./CaseEditor";
import { ProjectSettings } from "./ProjectSettings";

import { repositoryMessage, type Suite, type TestCase, type RepositoryPath } from "./repository";

const MCP = lazy(() => import("./MCP"));
const Integrations = lazy(() => import("./Integrations"));
const RunPanel = lazy(() => import("./RunPanel"));

export function RepositoryPage() {
  usePageTitle("Repository");
  const ws = useWorkspace();
  const { projectId = "" } = useParams();
  const { client } = useAuth();
  const path = { workspaceId: ws.data?.id ?? "", projectId };
  const project = useQuery({
    queryKey: ["project", path.workspaceId, projectId],
    enabled: !!ws.data,
    queryFn: async () => {
      const { data, response } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}",
        { params: { path } },
      );
      if (response.status === 404) return null;
      if (!data) throw new Error("project unavailable");
      return data;
    },
  });
  if (ws.isPending || ws.isError || !ws.data) return <WorkspaceState query={ws} />;
  if (project.isPending) return <p role="status">Loading project…</p>;
  if (project.isError) return <p role="alert">The project could not be loaded. Try again later.</p>;
  if (!project.data)
    return (
      <>
        <h2>Project not found</h2>
        <Link to={inWorkspace(ws.data, "/projects")}>Back to projects</Link>
      </>
    );
  return <Repository key={`${path.workspaceId}/${projectId}`} path={path} project={project.data} />;
}

function Repository({ path, project }: { path: RepositoryPath; project: Project }) {
  const { client } = useAuth();
  const queries = useQueryClient();
  const [searchParams] = useSearchParams();
  const [showRuns, setShowRuns] = useState(searchParams.has("automationRun"));
  const [suiteId, setSuiteId] = useState<string>();
  const [selected, setSelected] = useState<TestCase | "new">();
  const [deleted, setDeleted] = useState(false);
  const [search, setSearch] = useState("");
  const [query, setQuery] = useState("");
  const [status, setStatus] = useState<"draft" | "ready" | "deprecated" | undefined>();
  const [tag, setTag] = useState("");
  const [tagFilter, setTagFilter] = useState("");
  const [suiteTrash, setSuiteTrash] = useState(false);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const suites = useInfiniteQuery({
    queryKey: ["suites", path, suiteTrash],
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last: components["schemas"]["SuiteList"]) => last.nextCursor ?? undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/suites",
        { params: { path, query: { limit: 200, deleted: suiteTrash, cursor: pageParam } } },
      );
      if (!data) throw new Error("suites unavailable");
      return data;
    },
  });
  const cases = useInfiniteQuery({
    queryKey: ["cases", path, suiteId, deleted, query, status, tagFilter],
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last: components["schemas"]["CaseList"]) => last.nextCursor ?? undefined,
    queryFn: async ({ pageParam }) => {
      const { data } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases",
        {
          params: {
            path,
            query: { suiteId, deleted, q: query, status, tag: tagFilter, cursor: pageParam },
          },
        },
      );
      if (!data) throw new Error("cases unavailable");
      return data;
    },
  });
  const suiteRows = suites.data?.pages.flatMap((p) => p.items) ?? [];
  const caseRows = cases.data?.pages.flatMap((p) => p.items) ?? [];
  const currentSuite = suiteRows.find((s) => s.id === suiteId);
  const writable = !project.archivedAt;
  const refresh = async () => {
    await Promise.all([
      queries.invalidateQueries({ queryKey: ["suites", path] }),
      queries.invalidateQueries({ queryKey: ["cases", path] }),
      queries.invalidateQueries({ queryKey: ["planning", path, "cases"] }),
    ]);
  };
  const mutateSuite = async (suite: Suite, action: "delete" | "restore") => {
    setError(undefined);
    setBusy(true);
    try {
      const params = {
        path: { ...path, suiteId: suite.id },
        header: { "If-Match": ifMatch(suite.version) },
      };
      const result =
        action === "delete"
          ? await client.DELETE(
              "/api/v1/workspaces/{workspaceId}/projects/{projectId}/suites/{suiteId}",
              { params },
            )
          : await client.POST(
              "/api/v1/workspaces/{workspaceId}/projects/{projectId}/suites/{suiteId}/restore",
              { params },
            );
      if (!result.response.ok) {
        setError(repositoryMessage(result.error));
        return;
      }
      setSuiteId(undefined);
      setSelected(undefined);
      await refresh();
    } catch {
      setError("The service is unavailable. Try again.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <section aria-labelledby="repository-title">
      <h2 id="repository-title">{project.name}</h2>
      <p>
        {project.code} ·{" "}
        {project.archivedAt ? "Archived — repository is read-only" : "Test repository"}
      </p>
      {project.description && <p style={{ whiteSpace: "pre-wrap" }}>{project.description}</p>}
      <ProjectSettings project={project} path={path} />
      <Suspense fallback={null}>
        <Integrations key={project.id} path={path} />
      </Suspense>
      {can(project, "mcp.read_tools") && !project.archivedAt && (
        <Suspense fallback={<p role="status">Loading MCP…</p>}>
          <MCP key={project.id} path={path} />
        </Suspense>
      )}
      {can(project, "reports.read") && <Reports key={project.id} path={path} project={project} />}
      {can(project, "runs.read") && (
        <>
          <button
            className="secondary"
            aria-expanded={showRuns}
            onClick={() => setShowRuns(!showRuns)}
          >
            Plans and runs
          </button>
          {showRuns && (
            <Suspense fallback={<p role="status">Loading plans and runs…</p>}>
              <RunPanel path={path} project={project} />
            </Suspense>
          )}
        </>
      )}
      <h3>Suites</h3>
      <label>
        <input
          type="checkbox"
          checked={suiteTrash}
          onChange={(e) => {
            setSuiteTrash(e.target.checked);
            setSuiteId(undefined);
            setSelected(undefined);
          }}
        />{" "}
        Deleted suites
      </label>
      <button
        type="button"
        className="secondary"
        onClick={() => {
          setSuiteId(undefined);
          setSelected(undefined);
        }}
      >
        All suites
      </button>
      {suites.isPending ? (
        <p role="status">Loading suites…</p>
      ) : suites.isError ? (
        <p role="alert">Suites could not be loaded.</p>
      ) : (
        <>
          {suiteRows.length === 0 && <p>No {suiteTrash ? "deleted " : ""}suites.</p>}
          <ul className="plain">
            {suiteRows.map((s) => (
              <li key={s.id}>
                <button
                  type="button"
                  className="secondary"
                  aria-label={`Select suite ${s.name}`}
                  aria-pressed={suiteId === s.id}
                  onClick={() => {
                    setSuiteId(s.id);
                    setSelected(undefined);
                  }}
                >
                  {suiteLabel(s, suiteRows)}
                </button>
                {writable &&
                  s.permissions.includes(
                    s.deletedAt ? "repository.restore" : "repository.delete",
                  ) && (
                    <button
                      type="button"
                      className="secondary"
                      disabled={busy}
                      onClick={() => void mutateSuite(s, s.deletedAt ? "restore" : "delete")}
                    >
                      {s.deletedAt ? "Restore" : "Delete"} suite {s.name}
                    </button>
                  )}
              </li>
            ))}
          </ul>
          {suites.hasNextPage && (
            <button
              type="button"
              disabled={suites.isFetchingNextPage}
              onClick={() => void suites.fetchNextPage()}
            >
              Show more suites
            </button>
          )}
        </>
      )}
      {!suiteTrash && writable && can(project, "repository.create") && (
        <SuiteForm
          key={suiteId ?? "root"}
          path={path}
          parentId={suiteId}
          suites={suiteRows}
          onSaved={refresh}
        />
      )}
      {!suiteTrash && currentSuite && writable && can(project, "repository.update") && (
        <SuiteForm
          key={`${currentSuite.id}/${currentSuite.version}`}
          path={path}
          suite={currentSuite}
          suites={suiteRows}
          onSaved={refresh}
        />
      )}
      <h3>Cases{currentSuite ? ` in ${currentSuite.name}` : ""}</h3>
      <form
        onSubmit={(e) => {
          e.preventDefault();
          setQuery(search.trim());
          setTagFilter(tag.trim());
        }}
      >
        <label>
          Search cases
          <input value={search} maxLength={200} onChange={(e) => setSearch(e.target.value)} />
        </label>
        <label>
          Filter tag
          <input value={tag} maxLength={50} onChange={(e) => setTag(e.target.value)} />
        </label>
        <label>
          Filter status
          <select
            value={status ?? ""}
            onChange={(e) => setStatus((e.target.value || undefined) as typeof status)}
          >
            <option value="">All statuses</option>
            <option value="draft">Draft</option>
            <option value="ready">Ready</option>
            <option value="deprecated">Deprecated</option>
          </select>
        </label>
        <button type="submit">Search</button>
      </form>
      <label>
        <input
          type="checkbox"
          checked={deleted}
          onChange={(e) => {
            setDeleted(e.target.checked);
            setSelected(undefined);
          }}
        />{" "}
        Deleted cases
      </label>
      {!deleted && !suiteTrash && writable && can(project, "repository.create") && (
        <button type="button" onClick={() => setSelected("new")}>
          New case
        </button>
      )}
      {cases.isPending ? (
        <p role="status">Loading cases…</p>
      ) : cases.isError ? (
        <p role="alert">Cases could not be loaded.</p>
      ) : (
        <>
          {caseRows.length === 0 && <p>No matching cases.</p>}
          <ul className="plain">
            {caseRows.map((c) => (
              <li key={c.id}>
                <button
                  type="button"
                  className="secondary"
                  aria-label={`Open case ${c.displayId} ${c.content.title}`}
                  onClick={() => setSelected(c)}
                >
                  {c.displayId} · {c.content.title} · {c.content.status}
                </button>
              </li>
            ))}
          </ul>
          {cases.hasNextPage && (
            <button
              type="button"
              disabled={cases.isFetchingNextPage}
              onClick={() => void cases.fetchNextPage()}
            >
              Show more cases
            </button>
          )}
        </>
      )}
      <FormError message={error} />
      {selected && (
        <CaseEditor
          key={
            selected === "new" ? `new/${suiteId ?? "root"}` : `${selected.id}/${selected.version}`
          }
          path={path}
          initial={selected === "new" ? undefined : selected}
          suiteId={suiteId}
          suites={suiteRows}
          writable={writable}
          onSaved={async (c) => {
            setSelected(c);
            await refresh();
          }}
          onClose={() => setSelected(undefined)}
        />
      )}
    </section>
  );
}

function suiteLabel(suite: Suite, rows: Suite[]) {
  const parts = [suite.name];
  const seen = new Set([suite.id]);
  let parent = suite.parentId;
  while (parent && parts.length <= 32) {
    const p = rows.find((s) => s.id === parent);
    if (!p || seen.has(p.id)) break;
    seen.add(p.id);
    parts.unshift(p.name);
    parent = p.parentId;
  }
  return parts.join(" / ");
}

function SuiteForm({
  path,
  parentId,
  suite,
  suites,
  onSaved,
}: {
  path: RepositoryPath;
  parentId?: string;
  suite?: Suite;
  suites: Suite[];
  onSaved: () => Promise<void>;
}) {
  const { client } = useAuth();
  const [name, setName] = useState(suite?.name ?? "");
  const [parent, setParent] = useState(suite?.parentId ?? parentId ?? "");
  const [position, setPosition] = useState(suite?.position ?? 0);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        setError(undefined);
        setBusy(true);
        void (async () => {
          try {
            const body = { name, parentId: parent || null, position };
            const result = suite
              ? await client.PUT(
                  "/api/v1/workspaces/{workspaceId}/projects/{projectId}/suites/{suiteId}",
                  {
                    params: {
                      path: { ...path, suiteId: suite.id },
                      header: { "If-Match": ifMatch(suite.version) },
                    },
                    body,
                  },
                )
              : await client.POST("/api/v1/workspaces/{workspaceId}/projects/{projectId}/suites", {
                  params: { path },
                  body,
                });
            if (!result.data) {
              setError(repositoryMessage(result.error));
              return;
            }
            if (!suite) setName("");
            await onSaved();
          } catch {
            setError("The service is unavailable. Try again.");
          } finally {
            setBusy(false);
          }
        })();
      }}
    >
      <fieldset disabled={busy}>
        <legend>{suite ? "Edit suite" : "Create suite"}</legend>
        <label>
          {suite ? "Edit suite name" : "Suite name"}
          <input required maxLength={200} value={name} onChange={(e) => setName(e.target.value)} />
        </label>
        <label>
          {suite ? "Move suite under" : "Parent suite"}
          <select value={parent} onChange={(e) => setParent(e.target.value)}>
            <option value="">Project root</option>
            {suites
              .filter((s) => s.id !== suite?.id && !s.deletedAt)
              .map((s) => (
                <option key={s.id} value={s.id}>
                  {suiteLabel(s, suites)}
                </option>
              ))}
          </select>
        </label>
        <label>
          {suite ? "Suite position" : "New suite position"}
          <input
            type="number"
            min={0}
            max={2147483647}
            required
            value={position}
            onChange={(e) => setPosition(e.target.valueAsNumber)}
          />
        </label>
        <button type="submit">{suite ? "Save suite" : "Create suite"}</button>
      </fieldset>
      <FormError message={error} />
    </form>
  );
}
