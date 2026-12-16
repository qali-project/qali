import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { problemCode } from "../../api/client";
import { useSensitive } from "../admin/StepUp";
import { useAuth } from "../auth/AuthContext";
import type { RepositoryPath } from "./repository";

const credentials = "/api/v1/workspaces/{workspaceId}/projects/{projectId}/mcp-credentials";

export default function MCP({ path }: { path: RepositoryPath }) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button className="secondary" aria-expanded={open} onClick={() => setOpen(!open)}>
        MCP access
      </button>
      {open && <Tokens path={path} />}
    </>
  );
}

function Tokens({ path }: { path: RepositoryPath }) {
  const { client } = useAuth();
  const [name, setName] = useState("");
  const [days, setDays] = useState("30");
  const [token, setToken] = useState<string>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const { prompt, run } = useSensitive(setError);
  const list = useQuery({
    queryKey: ["mcp", path],
    retry: false,
    queryFn: async () => {
      const { data, error } = await client.GET(credentials, { params: { path } });
      if (!data) throw new Error(problemCode(error) ?? "unavailable");
      return data.items;
    },
  });
  const save = (credentialId?: string) =>
    run(async () => {
      setBusy(true);
      setToken(undefined);
      try {
        if (credentialId) {
          const { error } = await client.DELETE(`${credentials}/{credentialId}`, {
            params: { path: { ...path, credentialId } },
          });
          if (error) return problemCode(error) ?? "unavailable";
        } else {
          const { data, error } = await client.POST(credentials, {
            params: { path },
            body: { name: name.trim(), days: Number(days) },
          });
          if (!data) return problemCode(error) ?? "unavailable";
          setToken(data.token);
          setName("");
        }
        await list.refetch();
      } catch {
        return "unavailable";
      } finally {
        setBusy(false);
      }
    });
  return (
    <section aria-label="Read-only MCP" className="panel">
      <h3>Read-only MCP</h3>
      <p>
        Connect a trusted client to <code>{location.origin}/mcp</code> with a bearer token. It can
        read this project within your current permissions.
      </p>
      {prompt}
      {error && <p role="alert">{error}</p>}
      {token && (
        <>
          <label>
            One-time MCP token
            <input readOnly value={token} autoComplete="off" />
          </label>
          <button onClick={() => setToken(undefined)}>Hide MCP token</button>
        </>
      )}
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void save();
        }}
      >
        <label>
          Token name
          <input required value={name} onChange={(e) => setName(e.target.value)} maxLength={64} />
        </label>
        <label>
          Valid for days
          <input
            type="number"
            min="1"
            max="90"
            required
            value={days}
            onChange={(e) => setDays(e.target.value)}
          />
        </label>
        <button disabled={busy || !name.trim() || !!token}>Issue MCP token</button>
      </form>
      {list.isPending && <p role="status">Loading tokens…</p>}
      {list.isError && (
        <p role="alert">
          Could not load tokens. <button onClick={() => void list.refetch()}>Retry</button>
        </p>
      )}
      {list.data?.length === 0 && <p>No active MCP tokens.</p>}
      {list.data?.map((item) => (
        <p key={item.id}>
          {item.name} · expires {new Date(item.expiresAt).toLocaleString()}{" "}
          <button disabled={busy} onClick={() => void save(item.id)}>
            Revoke {item.name}
          </button>
        </p>
      ))}
    </section>
  );
}
