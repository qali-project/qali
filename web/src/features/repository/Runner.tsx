import { JiraActions } from "./Integrations";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef, useState } from "react";
import type { components } from "../../generated/api";
import { useAuth } from "../auth/AuthContext";
import { ifMatch } from "../admin/workspace";
import { declaredType } from "../attachments/AttachmentPanel";
import type { RepositoryPath } from "./repository";
import { canSave, suggested, type Result, type Step } from "./execution";

type Models = components["schemas"];
type Props = { path: RepositoryPath; runId: string; item: Models["RunCase"]; state: string };
const base = "/api/v1/workspaces/{workspaceId}/projects/{projectId}" as const;
const attempts = `${base}/runs/{runId}/cases/{caseId}/attempts` as const;
const defect = `${base}/attempts/{attemptId}/defect` as const;
const evidence = `${base}/attempts/{attemptId}/evidence` as const;

export function Runner(props: Props) {
  const { item } = props;
  return (
    <>
      {item.canSubmit && <Entry {...props} />}
      {item.current.sequence > 0 && <History key={item.current.sequence} {...props} />}
    </>
  );
}

function Entry({ path, runId, item }: Props) {
  const { client } = useAuth();
  const queries = useQueryClient();
  const [steps, setSteps] = useState<Step[]>(() =>
    item.content.steps.map(() => ({ status: "untested", comment: "" })),
  );
  const [choice, setChoice] = useState<Result["status"] | "">("");
  const [comment, setComment] = useState("");
  const [duration, setDuration] = useState("0");
  const retry = useRef<{ payload: string; key: string } | null>(null);
  const overall = choice || suggested(steps);
  const submit = useMutation({
    mutationFn: async (status: Result["status"]) => {
      const body = { steps, status, comment, durationMs: Number(duration) };
      const payload = JSON.stringify(body);
      if (retry.current?.payload !== payload) retry.current = { payload, key: crypto.randomUUID() };
      const { data, error } = await client.POST(attempts, {
        params: {
          path: { ...path, runId, caseId: item.caseId },
          header: { "Idempotency-Key": retry.current.key },
        },
        body,
      });
      if (!data) throw new Error("Execution request failed", { cause: error });
      return data;
    },
    onSuccess: async () => {
      retry.current = null;
      await Promise.all([
        queries.invalidateQueries({ queryKey: ["run", path, runId] }),
        queries.invalidateQueries({ queryKey: ["integrations", path] }),
        queries.invalidateQueries({ queryKey: ["planning", path, "reports"] }),
      ]);
    },
  });
  const change = (i: number, patch: Partial<Step>) => {
    setSteps(steps.map((s, j) => (i === j ? { ...s, ...patch } : s)));
    if (patch.status) setChoice("");
    submit.reset();
  };
  const options = ["passed", "failed", "blocked", "skipped"].map((s) => (
    <option key={s} value={s}>
      {s}
    </option>
  ));
  return (
    <fieldset disabled={submit.isPending}>
      <legend>Execute {item.displayId}</legend>
      {steps.map((step, i) => (
        <div className="execution-step" key={i}>
          <label>
            Step {i + 1} result
            <select
              value={step.status}
              onChange={(e) => change(i, { status: e.target.value as Step["status"] })}
            >
              <option value="untested">untested</option>
              {options}
            </select>
          </label>
          <label>
            Step {i + 1} comment{step.status === "blocked" && " (required)"}
            <input
              maxLength={10000}
              required={step.status === "blocked"}
              value={step.comment}
              onChange={(e) => change(i, { comment: e.target.value })}
            />
          </label>
        </div>
      ))}
      <label>
        Overall result
        <select value={overall} onChange={(e) => setChoice(e.target.value as typeof choice)}>
          <option value="">Choose a result</option>
          {options}
        </select>
      </label>
      {overall === "passed" && !canSave(steps, overall) && (
        <p role="alert">A failed or blocked step prevents a pass.</p>
      )}
      <label>
        Duration (ms)
        <input
          type="number"
          min="0"
          step="1"
          max="90071992547409"
          value={duration}
          onChange={(e) => setDuration(e.target.value)}
        />
      </label>
      <label>
        Result comment
        <textarea value={comment} maxLength={10000} onChange={(e) => setComment(e.target.value)} />
      </label>
      {item.current.sequence > 0 && (
        <p>Saving adds a new attempt and keeps the previous results.</p>
      )}
      <button
        disabled={
          !canSave(steps, overall) ||
          !duration ||
          !Number.isSafeInteger(+duration) ||
          +duration < 0 ||
          +duration > 90071992547409
        }
        onClick={() => overall && submit.mutate(overall)}
      >
        Save result
      </button>
      {submit.isError && (
        <p role="alert">Could not save. Check the run and retry with the same entries.</p>
      )}
      {submit.isSuccess && <p role="status">Saved attempt {submit.data.sequence}.</p>}
    </fieldset>
  );
}

function History({ path, runId, item, state }: Props) {
  const { client } = useAuth();
  const [sequence, setSequence] = useState(item.current.sequence);
  const query = useQuery({
    queryKey: ["attempt", path, runId, item.caseId, sequence, state, item.canSubmit],
    queryFn: async () => {
      const { data, error } = await client.GET(attempts, {
        params: { path: { ...path, runId, caseId: item.caseId }, query: { sequence } },
      });
      if (!data) throw new Error("Execution request failed", { cause: error });
      return data;
    },
  });
  return (
    <fieldset>
      <legend>History {item.displayId}</legend>
      <div className="actions">
        <button
          className="secondary"
          disabled={sequence === 1}
          onClick={() => setSequence(sequence - 1)}
        >
          Previous attempt
        </button>
        <button
          className="secondary"
          disabled={sequence === item.current.sequence}
          onClick={() => setSequence(sequence + 1)}
        >
          Next attempt
        </button>
      </div>
      {query.isPending ? (
        <p role="status">Loading attempt…</p>
      ) : query.isError ? (
        <p role="alert">
          Attempt unavailable. <button onClick={() => void query.refetch()}>Retry</button>
        </p>
      ) : (
        <Attempt
          key={query.data.attempt.id}
          path={path}
          detail={query.data}
          refresh={async () => {
            await query.refetch();
          }}
        />
      )}
    </fieldset>
  );
}

function Attempt({
  path,
  detail,
  refresh,
}: {
  path: RepositoryPath;
  detail: Models["AttemptDetail"];
  refresh: () => Promise<void>;
}) {
  const { client } = useAuth();
  const queries = useQueryClient();
  const { attempt, defect: issue } = detail;
  const target = { ...path, attemptId: attempt.id };
  const [title, setTitle] = useState("");
  const [file, setFile] = useState<File>();
  const input = useRef<HTMLInputElement>(null);
  const files = useQuery({
    queryKey: ["evidence", target],
    queryFn: async () => {
      const { data, error } = await client.GET(evidence, { params: { path: target } });
      if (!data) throw new Error("Execution request failed", { cause: error });
      return data.items;
    },
  });
  const save = useMutation({
    mutationFn: async () => {
      const response = issue
        ? await client.PUT(defect, {
            params: { path: target, header: { "If-Match": ifMatch(issue.version) } },
            body: { state: issue.state === "open" ? "resolved" : "open" },
          })
        : await client.POST(defect, { params: { path: target }, body: { title } });
      if (!response.data) throw new Error("Defect request failed", { cause: response.error });
    },
    onSuccess: async () => {
      await Promise.all([
        refresh(),
        queries.invalidateQueries({ queryKey: ["integrations", path] }),
        queries.invalidateQueries({ queryKey: ["planning", path, "reports"] }),
      ]);
    },
  });
  const upload = useMutation({
    mutationFn: async (f: File) => {
      const { data, error } = await client.POST(evidence, {
        params: { path: target, query: { filename: f.name, mediaType: declaredType(f) } },
        headers: { "Content-Type": "application/octet-stream" },
        body: "",
        bodySerializer: () => f,
      });
      if (!data) throw new Error("Execution request failed", { cause: error });
    },
    onSuccess: async () => {
      setFile(undefined);
      if (input.current) input.current.value = "";
      await files.refetch();
    },
  });
  const download = useMutation({
    mutationFn: async (f: Models["Attachment"]) => {
      const { data, error } = await client.GET(`${evidence}/{objectId}`, {
        params: { path: { ...target, objectId: f.id } },
        parseAs: "blob",
      });
      if (!data) throw new Error("Execution request failed", { cause: error });
      const link = document.createElement("a");
      link.href = URL.createObjectURL(data);
      link.download = f.name;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    },
  });
  return (
    <>
      <p>
        Attempt {attempt.sequence} · {attempt.status} · {attempt.durationMs.toLocaleString()} ms ·{" "}
        {new Date(attempt.createdAt).toLocaleString()}
      </p>
      <p>{attempt.comment}</p>
      <ol>
        {attempt.steps.map((s, i) => (
          <li key={i}>
            {s.status} {s.comment}
          </li>
        ))}
      </ol>
      {issue && (
        <p>
          {issue.title} · {issue.state}
        </p>
      )}
      {issue && detail.canLink && <JiraActions path={path} detail={detail} refresh={refresh} />}
      {detail.canFile && (
        <label>
          Defect title
          <input maxLength={200} value={title} onChange={(e) => setTitle(e.target.value)} />
        </label>
      )}
      {(detail.canFile || detail.canChange) && (
        <button
          disabled={save.isPending || (!issue && !title.trim())}
          onClick={() => save.mutate()}
        >
          {issue ? (issue.state === "open" ? "Resolve defect" : "Reopen defect") : "File defect"}
        </button>
      )}
      {save.isError && (
        <p role="alert">
          Could not save defect. <button onClick={() => void refresh()}>Refresh attempt</button>
        </p>
      )}
      {files.isPending ? (
        <p role="status">Loading evidence…</p>
      ) : files.isError ? (
        <p role="alert">
          Evidence unavailable. <button onClick={() => void files.refetch()}>Retry</button>
        </p>
      ) : files.data.length ? (
        files.data.map((f) => (
          <button
            key={f.id}
            className="secondary"
            disabled={download.isPending}
            onClick={() => download.mutate(f)}
          >
            Download {f.name}
          </button>
        ))
      ) : (
        <p>No evidence yet.</p>
      )}
      {detail.canAttach && (
        <>
          <label>
            Evidence file
            <input
              type="file"
              ref={input}
              disabled={upload.isPending}
              onChange={(e) => setFile(e.target.files?.[0])}
            />
          </label>
          <button disabled={!file || upload.isPending} onClick={() => file && upload.mutate(file)}>
            Attach evidence
          </button>
        </>
      )}
      {upload.isError && (
        <p role="alert">Could not attach file. Check file size, type and access.</p>
      )}
      {download.isError && <p role="alert">Download failed. Check your access and retry.</p>}
    </>
  );
}
