import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useId, useRef, useState } from "react";
import { problemCode } from "../../api/client";
import { FormError } from "../../components/TextField";
import type { components } from "../../generated/api";
import { useAuth } from "../auth/AuthContext";
import { ifMatch } from "../admin/workspace";
import type { RepositoryPath } from "../repository/repository";

type Attachment = components["schemas"]["Attachment"];
type Props = {
  path: RepositoryPath;
  caseId: string;
  currentVersion: number;
  version?: number;
  editable: boolean;
  canEdit?: boolean;
  onChanged?: () => Promise<void>;
};
function message(problem: unknown) {
  switch (problemCode(problem)) {
    case "version_mismatch":
      return "The case changed. Reload the case before changing attachments.";
    case "attachment_quota":
      return "The storage quota or the limit of 200 attachments per case has been reached.";
    case "attachment_type":
      return "Use a PNG, JPEG, PDF, TXT, LOG or CSV file whose content matches its type.";
    case "attachment_size":
    case "body_too_large":
      return "The file is empty or exceeds the upload limit.";
    case "forbidden":
      return "You do not have permission to change attachments.";
    case "not_found":
      return "This attachment is no longer available in this revision.";
    default:
      return "The attachment operation failed. Try again.";
  }
}
export function declaredType(file: File) {
  if (file.type) return file.type;
  const ext = file.name.split(".").at(-1)?.toLowerCase();
  switch (ext) {
    case "png":
      return "image/png";
    case "jpg":
    case "jpeg":
      return "image/jpeg";
    case "pdf":
      return "application/pdf";
    case "csv":
      return "text/csv";
    default:
      return "text/plain";
  }
}

export function AttachmentPanel({
  path,
  caseId,
  currentVersion,
  version,
  editable,
  canEdit = editable,
  onChanged,
}: Props) {
  const { client } = useAuth();
  const queries = useQueryClient();
  const inputId = useId();
  const heading = useId();
  const [file, setFile] = useState<File>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const controller = useRef<AbortController | null>(null);
  useEffect(() => () => controller.current?.abort(), []);
  const listing = useQuery({
    queryKey: ["attachments", path, caseId, version, currentVersion],
    queryFn: async () => {
      const { data } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/attachments",
        { params: { path: { ...path, caseId }, query: { version } } },
      );
      if (!data) throw new Error("attachments unavailable");
      return data;
    },
  });
  const canChange =
    editable && version === undefined && listing.data?.caseVersion === currentVersion;
  const changed = async () => {
    await queries.invalidateQueries({ queryKey: ["attachments", path, caseId] });
    await onChanged?.();
  };
  const upload = async () => {
    if (!file || !listing.data || !canChange) return;
    if (file.size === 0 || file.size > listing.data.maxFileBytes) {
      setError("The file is empty or exceeds the upload limit.");
      return;
    }
    setError(undefined);
    setBusy(true);
    const abort = new AbortController();
    controller.current = abort;
    try {
      const result = await client.POST(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/attachments",
        {
          params: {
            path: { ...path, caseId },
            query: { filename: file.name, mediaType: declaredType(file) },
            header: { "If-Match": ifMatch(currentVersion) },
          },
          headers: { "Content-Type": "application/octet-stream" },
          // The generated binary schema is string-typed. The custom serializer sends
          // the original File directly without text conversion or a JSON wrapper.
          body: "",
          bodySerializer: () => file,
          signal: abort.signal,
        },
      );
      if (!result.data) {
        setError(message(result.error));
        return;
      }
      setFile(undefined);
      await changed();
    } catch {
      setError("The upload was interrupted. Reload the case before retrying.");
    } finally {
      setBusy(false);
      controller.current = null;
    }
  };
  const remove = async (attachment: Attachment) => {
    if (!canChange) return;
    setBusy(true);
    setError(undefined);
    const abort = new AbortController();
    controller.current = abort;
    try {
      const result = await client.DELETE(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/attachments/{attachmentId}",
        {
          params: {
            path: { ...path, caseId, attachmentId: attachment.id },
            header: { "If-Match": ifMatch(currentVersion) },
          },
          signal: abort.signal,
        },
      );
      if (!result.data) {
        setError(message(result.error));
        return;
      }
      await changed();
    } catch {
      setError("The change was interrupted. Reload the case before retrying.");
    } finally {
      setBusy(false);
      controller.current = null;
    }
  };
  const download = async (attachment: Attachment) => {
    setBusy(true);
    setError(undefined);
    const abort = new AbortController();
    controller.current = abort;
    try {
      const { data, error } = await client.GET(
        "/api/v1/workspaces/{workspaceId}/projects/{projectId}/test-cases/{caseId}/attachments/{attachmentId}/content",
        {
          params: { path: { ...path, caseId, attachmentId: attachment.id }, query: { version } },
          parseAs: "blob",
          signal: abort.signal,
        },
      );
      if (!data) {
        setError(message(error));
        return;
      }
      const href = URL.createObjectURL(data);
      const anchor = document.createElement("a");
      anchor.href = href;
      anchor.download = attachment.name;
      document.body.append(anchor);
      anchor.click();
      anchor.remove();
      window.setTimeout(() => URL.revokeObjectURL(href), 1000);
    } catch {
      setError("The download was interrupted. Try again.");
    } finally {
      setBusy(false);
      controller.current = null;
    }
  };
  return (
    <section aria-labelledby={heading}>
      {version ? (
        <h6 id={heading}>Attachments in version {version}</h6>
      ) : (
        <h4 id={heading}>Attachments</h4>
      )}
      {listing.isPending ? (
        <p role="status">Loading attachments…</p>
      ) : listing.isError ? (
        <p role="alert">Attachments could not be loaded. Reload the case to try again.</p>
      ) : (
        <>
          {listing.data.items.length === 0 ? (
            <p>No attachments.</p>
          ) : (
            <ul className="plain">
              {listing.data.items.map((a) => (
                <li key={a.id}>
                  {a.name} · {a.size.toLocaleString()} bytes{" "}
                  <button
                    type="button"
                    className="secondary"
                    disabled={busy}
                    onClick={() => void download(a)}
                    aria-label={`Download ${a.name}`}
                  >
                    Download
                  </button>
                  {version === undefined && canEdit && (
                    <button
                      type="button"
                      className="secondary"
                      disabled={busy || !canChange}
                      onClick={() => void remove(a)}
                      aria-label={`Remove ${a.name}`}
                    >
                      Remove
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
          {version === undefined && canEdit && (
            <>
              {canEdit && !editable && (
                <p>
                  Save any edits before changing attachments. Editing also requires write access to
                  an active case.
                </p>
              )}
              {editable && !canChange && (
                <p role="status">The case changed. Reload it before changing attachments.</p>
              )}
              {canEdit && (
                <form
                  onSubmit={(e) => {
                    e.preventDefault();
                    void upload();
                  }}
                >
                  <fieldset disabled={busy || !canChange}>
                    <legend>Add evidence</legend>
                    <label htmlFor={inputId}>Attachment file</label>
                    <input
                      id={inputId}
                      type="file"
                      accept=".png,.jpg,.jpeg,.pdf,.txt,.log,.csv"
                      onChange={(e) => {
                        setError(undefined);
                        setFile(e.target.files?.[0]);
                      }}
                    />
                    <p>
                      PNG, JPEG, PDF, TXT, LOG or CSV. Maximum{" "}
                      {(listing.data.maxFileBytes / 1048576).toLocaleString()} MiB per file.
                      Retained case history keeps its attachments.
                    </p>
                    <button type="submit" disabled={!file || listing.data.items.length >= 200}>
                      Upload attachment
                    </button>
                  </fieldset>
                </form>
              )}
            </>
          )}
        </>
      )}
      {busy && <p role="status">Processing attachment…</p>}
      <FormError message={error} />
    </section>
  );
}

export function HistoricalAttachments(props: Omit<Props, "editable" | "onChanged">) {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        type="button"
        className="secondary"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        {open ? "Hide" : "Show"} attachments in version {props.version}
      </button>
      {open && <AttachmentPanel {...props} editable={false} />}
    </>
  );
}
