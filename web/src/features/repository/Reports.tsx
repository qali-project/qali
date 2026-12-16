import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import type { components } from "../../generated/api";
import { useAuth } from "../auth/AuthContext";
import { can, type Project } from "../admin/workspace";
import type { RepositoryPath } from "./repository";

const reports = "/api/v1/workspaces/{workspaceId}/projects/{projectId}/reports" as const;
const percent = (bp: number | null) =>
  bp === null
    ? "—"
    : (bp / 100).toLocaleString(undefined, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) +
      "%";

function Summary({ row }: { row: components["schemas"]["RunReport"] }) {
  return (
    <article style={{ overflowWrap: "anywhere" }}>
      <h4>{row.name}</h4>
      <p>
        {row.source} · {row.state} ·{" "}
        <time dateTime={row.createdAt}>{new Date(row.createdAt).toLocaleString()}</time>
      </p>
      <p>
        <strong>Progress {percent(row.progress)}</strong> · Pass rate {percent(row.passRate)} ·
        Total {row.total}
      </p>
      {row.progress !== null && (
        <progress aria-label={"Progress for " + row.name} max={10000} value={row.progress} />
      )}
      <p>
        Passed {row.passed} · Failed {row.failed} · Blocked {row.blocked} · Skipped {row.skipped} ·
        Untested {row.untested}
      </p>
      <p>
        Manual {row.manual} · Automated {row.automated} · Retries {row.retryCount} · Defects{" "}
        {row.defects}
      </p>
      <p>
        Duration {row.durationMs.toLocaleString()} ms · Elapsed{" "}
        {row.elapsedMs === null ? "—" : row.elapsedMs.toLocaleString() + " ms"}
      </p>
    </article>
  );
}

export function Reports({ path, project }: { path: RepositoryPath; project: Project }) {
  const [open, setOpen] = useState(false);
  const [source, setSource] = useState("");
  const [state, setState] = useState("");
  const [pages, setPages] = useState<string[]>([]);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const { client } = useAuth();
  const query = {
    source: source || undefined,
    state: state || undefined,
    cursor: pages.at(-1),
    limit: 10,
  };
  const history = useQuery({
    queryKey: ["planning", path, "reports", query],
    enabled: open,
    queryFn: async () => {
      const { data } = await client.GET(reports, { params: { path, query } });
      if (!data) throw new Error("Reports unavailable");
      return data;
    },
  });
  const next = history.data?.nextCursor;
  const navigate = (to: string[]) => {
    setPages(to);
    setFailed(false);
  };
  const download = async () => {
    setBusy(true);
    setFailed(false);
    try {
      const { data } = await client.GET(`${reports}.csv`, {
        params: { path, query },
        parseAs: "blob",
      });
      if (!data) throw new Error("Export unavailable");
      const link = document.createElement("a");
      link.href = URL.createObjectURL(data);
      link.download = `run-reports-${pages.length + 1}.csv`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <button className="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>
        Reports
      </button>
      {open && (
        <section aria-label="Run reports">
          <h3>Recent runs</h3>
          <p>
            Progress includes skipped tests. Pass rate excludes skipped and untested cases. Duration
            uses current attempts. Defects include earlier attempts.
          </p>
          <label>
            Run source
            <select
              value={source}
              onChange={(e) => {
                setSource(e.target.value);
                navigate([]);
              }}
            >
              <option value="">All sources</option>
              <option value="manual">Manual</option>
              <option value="automated">Automated</option>
            </select>
          </label>
          <label>
            Run state
            <select
              value={state}
              onChange={(e) => {
                setState(e.target.value);
                navigate([]);
              }}
            >
              <option value="">All states</option>
              {["planned", "active", "paused", "completed", "aborted"].map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
          </label>
          <button
            className="secondary"
            disabled={history.isFetching}
            onClick={() => void history.refetch()}
          >
            Refresh reports
          </button>
          {history.isPending ? (
            <p role="status">Loading reports…</p>
          ) : history.isError ? (
            <p role="alert">Could not load reports. Try refreshing.</p>
          ) : (
            <>
              <p role="status">
                {history.data.items.length === 0
                  ? "No matching runs."
                  : "Page " + (pages.length + 1)}
              </p>
              {can(project, "reports.export") && history.data.items.length > 0 && (
                <button disabled={busy || history.isFetching} onClick={() => void download()}>
                  {busy ? "Exporting…" : "Export page as CSV"}
                </button>
              )}
              {failed && <p role="alert">Could not export reports.</p>}
              {history.data.items.map((row) => (
                <Summary key={row.id} row={row} />
              ))}
            </>
          )}
          {pages.length > 0 && (
            <button onClick={() => navigate(pages.slice(0, -1))}>Newer runs</button>
          )}
          {next && !history.isError && (
            <button onClick={() => navigate([...pages, next])}>Older runs</button>
          )}
        </section>
      )}
    </>
  );
}
