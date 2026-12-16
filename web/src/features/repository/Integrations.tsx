import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../generated/api";
import { problemCode } from "../../api/client";
import { useSensitive } from "../admin/StepUp";
import { can, useWorkspace } from "../admin/workspace";
import { useAuth } from "../auth/AuthContext";
import type { RepositoryPath } from "./repository";

type Models = components["schemas"];
const base = "/api/v1/workspaces/{workspaceId}/projects/{projectId}" as const;
const pathName = `${base}/integrations` as const;

export default function Integrations({ path }: { path: RepositoryPath }) {
  const ws = useWorkspace();
  const [open, setOpen] = useState(false);
  if (!can(ws.data, "integrations.read")) return null;
  return (
    <>
      <button className="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>
        Integrations
      </button>
      {open && <Settings path={path} />}
    </>
  );
}

function Settings({ path }: { path: RepositoryPath }) {
  const { client } = useAuth();
  const [kind, setKind] = useState("webhook");
  const [selected, select] = useState<Models["InstallationView"]>();
  const [remove, setRemove] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string>();
  const { prompt, run } = useSensitive(setError);
  const cache = useQueryClient();
  const query = useQuery({
    queryKey: ["integrations", path],
    retry: false,
    queryFn: async () => {
      const { data } = await client.GET(pathName, { params: { path } });
      if (!data) throw new Error("Integrations unavailable");
      return data;
    },
  });
  const reset = () => {
    select(undefined);
    setRemove(false);
    setError(undefined);
  };
  const submit = (operation: () => Promise<{ error?: unknown }>) =>
    run(async () => {
      setBusy(true);
      try {
        const response = await operation();
        if (response.error) return problemCode(response.error) ?? "unavailable";
        reset();
        await Promise.all([
          query.refetch(),
          cache.invalidateQueries({ queryKey: ["attempt", path] }),
        ]);
        return undefined;
      } catch {
        return "unavailable";
      } finally {
        setBusy(false);
      }
    });
  const jira = kind === "jira";
  return (
    <section aria-label="Project integrations">
      <h3>Project integrations</h3>
      {prompt}
      {error && <p role="alert">{error}</p>}
      {query.isPending ? (
        <p role="status">Loading integrations…</p>
      ) : query.isError ? (
        <p role="alert">
          Could not load integrations. <button onClick={() => void query.refetch()}>Retry</button>
        </p>
      ) : (
        <>
          {!query.data.installations.length && <p>No integrations installed.</p>}
          {query.data.installations.map((item) => (
            <p key={item.id}>
              <strong>{item.kind}</strong> · {item.host} {item.projectKey} <br />
              Installation ID {item.id}{" "}
              <button
                disabled={busy}
                onClick={() => {
                  reset();
                  select(item);
                  setKind(item.kind);
                }}
              >
                Rotate {item.kind} secret
              </button>
              <button
                disabled={busy}
                onClick={() => {
                  select(item);
                  setRemove(true);
                }}
              >
                Remove {item.kind}
              </button>
            </p>
          ))}
          {remove && selected ? (
            <p>
              Remove {selected.kind} and its links and delivery history?
              <button
                disabled={busy}
                onClick={() =>
                  void submit(() =>
                    client.DELETE(`${pathName}/{installationId}`, {
                      params: { path: { ...path, installationId: selected.id } },
                    }),
                  )
                }
              >
                Confirm removal
              </button>
              <button onClick={reset}>Cancel</button>
            </p>
          ) : (
            <form
              key={selected?.id ?? kind}
              autoComplete="off"
              onSubmit={(e) => {
                e.preventDefault();
                const form = e.currentTarget;
                const data = new FormData(form);
                const field = (name: string) => {
                  const value = data.get(name);
                  return typeof value === "string" ? value : "";
                };
                const credentials = {
                  secret: field("secret"),
                  callbackKey: jira ? field("callbackKey") : undefined,
                };
                const body = {
                  kind,
                  destination: field("destination"),
                  projectKey: jira ? field("projectKey") : undefined,
                  issueType: jira ? field("issueType") : undefined,
                  ...credentials,
                };
                form.reset();
                void submit(() =>
                  selected
                    ? client.POST(`${pathName}/{installationId}/rotate`, {
                        params: { path: { ...path, installationId: selected.id } },
                        body: credentials,
                      })
                    : client.POST(pathName, { params: { path }, body }),
                );
              }}
            >
              <fieldset disabled={busy}>
                <legend>{selected ? "Rotate credentials" : "Install a connection"}</legend>
                {!selected && (
                  <>
                    <label>
                      Provider
                      <select value={kind} onChange={(e) => setKind(e.target.value)}>
                        <option value="webhook">Signed webhook</option>
                        <option value="jira">Jira Cloud</option>
                      </select>
                    </label>
                    <label>
                      {jira ? "Cloud ID" : "Webhook HTTPS URL"}
                      <input required name="destination" type={jira ? "text" : "url"} />
                    </label>
                    {jira && (
                      <>
                        <label>
                          Allowed Jira project key
                          <input required name="projectKey" placeholder="APP" />
                        </label>
                        <label>
                          Issue type ID
                          <input required name="issueType" inputMode="numeric" />
                        </label>
                      </>
                    )}
                  </>
                )}
                <label>
                  {jira ? "Scoped service account token" : "Signing secret"}
                  <input
                    name="secret"
                    type="password"
                    autoComplete="new-password"
                    required
                    minLength={32}
                    maxLength={4096}
                  />
                </label>
                {jira && (
                  <label>
                    Separate relay signing secret
                    <input
                      name="callbackKey"
                      type="password"
                      autoComplete="new-password"
                      required
                      minLength={32}
                      maxLength={256}
                    />
                  </label>
                )}
                <p>
                  Use a unique random secret of at least 32 characters. Save it before submitting.
                </p>
                <button>{selected ? "Confirm rotation" : "Install integration"}</button>
                {selected && (
                  <button type="button" onClick={reset}>
                    Cancel
                  </button>
                )}
              </fieldset>
            </form>
          )}
          <h4>Webhook deliveries</h4>
          <button className="secondary" onClick={() => void query.refetch()}>
            Refresh deliveries
          </button>
          {!query.data.deliveries.length && <p>No recent deliveries.</p>}
          {query.data.deliveries.map((d) => (
            <p key={d.id}>
              {new Date(d.createdAt).toLocaleString()} · {d.event} · {d.state} · Attempts{" "}
              {d.attempts} · HTTP {d.code || "—"}
              {d.state === "dead" && (
                <button
                  disabled={busy}
                  onClick={() =>
                    void submit(() =>
                      client.POST(`${pathName}/deliveries/{deliveryId}/retry`, {
                        params: { path: { ...path, deliveryId: d.id } },
                      }),
                    )
                  }
                >
                  Retry delivery
                </button>
              )}
            </p>
          ))}
        </>
      )}
    </section>
  );
}

export function JiraActions({
  path,
  detail,
  refresh,
}: {
  path: RepositoryPath;
  detail: Models["AttemptDetail"];
  refresh: () => Promise<void>;
}) {
  const { client } = useAuth();
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const send = async (action: string) => {
    setBusy(true);
    setMessage("");
    try {
      const { data } = await client.POST(`${base}/attempts/{attemptId}/jira`, {
        params: { path: { ...path, attemptId: detail.attempt.id } },
        body: { action, issueKey: key.trim() },
      });
      if (!data) throw new Error("Request failed");
      setMessage(data.issueKey + " · " + data.state);
    } catch {
      setMessage("Could not verify the issue. Check Jira before creating another issue.");
    } finally {
      await refresh();
      setBusy(false);
    }
  };
  return (
    <fieldset disabled={busy}>
      <legend>Jira Cloud</legend>
      {detail.jiraKey ? (
        <>
          <strong>{detail.jiraKey}</strong>{" "}
          <button onClick={() => void send("sync")}>Sync status from Jira</button>
        </>
      ) : (
        <>
          <label>
            Jira issue key
            <input value={key} onChange={(e) => setKey(e.target.value)} placeholder="APP-123" />
          </label>
          <button disabled={!key.trim()} onClick={() => void send("lookup")}>
            Find issue
          </button>
          <button disabled={!key.trim()} onClick={() => void send("link")}>
            Link issue
          </button>
          {detail.jiraPending ? (
            <p>Creation requested. Check the mapped project and link the existing issue by key.</p>
          ) : (
            <button onClick={() => void send("create")}>Create Jira issue from defect title</button>
          )}
        </>
      )}
      <p role="status">{busy ? "Contacting Jira…" : message}</p>
    </fieldset>
  );
}
