# Project integrations

An administrator with recent MFA can open **Integrations** in a project.
Each project can have one outgoing webhook and one Jira Cloud connection.
Store the credentials in your secret manager before submitting them. The UI
shows the host, mapping and installation ID. Rotation replaces the old
credentials immediately for new requests. Removing an installation deletes
its mappings and delivery history. Reinstall to change a destination.

The default Compose application network is internal. Outbound HTTPS requires
explicit operator approval. The [egress overlay](../../deploy/compose/compose.oidc.yaml)
adds an external network to Qali only. Restrict outbound access at the network
boundary to DNS and the approved hosts on TCP 443. Keep private issuer access
disabled. The integration client uses direct HTTPS, checks DNS answers on
connection and refuses redirects and non-public addresses.

## Signed webhooks

Enter a public HTTPS endpoint and a unique random signing secret of at least
32 characters. Each request contains a JSON object with `id`, `projectId`,
`targetId`, `event` and `createdAt`. Events include `result.submitted`,
`run.completed`, `automation.completed`, `defect.created` and `defect.updated`.

1. Check that `X-Qali-Timestamp` is a Unix timestamp within five minutes.
2. Compute HMAC-SHA256 using the UTF-8 signing secret over the ASCII timestamp,
   one literal dot and the original request bytes. Compare `sha256=` followed by
   lowercase hexadecimal with `X-Qali-Signature` in constant time.
3. Check the expected project and deduplicate by event ID. Return a 2xx response
   after durable acceptance. Retries reuse the ID and sign with a fresh timestamp.

Transport failures, 408, 429 and 5xx responses use the job queue's exponential
backoff for up to five attempts. Other unsuccessful HTTP responses go directly
to dead letter. Administrators can retry a dead delivery. History shows up to
100 recent events within 30 days. Qali stores delivery metadata only.

## Jira Cloud

Use a dedicated [scoped service account token](https://support.atlassian.com/user-management/docs/manage-api-tokens-for-service-accounts/)
with read and create permissions limited to the intended Jira project.
Provide the cloud UUID, allowed uppercase project key, numeric issue type ID,
token and a separate random relay signing secret. The adapter uses
[Jira Cloud REST v3](https://developer.atlassian.com/cloud/jira/platform/rest/v3/api-group-issues/).
Choose an issue type that allows creation with project, type and summary.

In a failed or blocked attempt, file a defect. A tester with external linking
permission can look up a Jira issue by exact key, link it or create one from
the defect title. Only the title and configured project and type are sent on
creation. Each defect links to one issue. If creation has an uncertain outcome,
check Jira and link the existing key. Automatic duplicate creation is blocked.

**Sync status from Jira** reads the remote status category. Done resolves the
defect. New and In Progress reopen it on a newer update. Manual edits never
write to Jira. Sync leaves recorded test results intact.

### Optional signed relay

For automatic updates, a trusted relay can send a notification to
`POST /api/v1/workspaces/{workspaceId}/projects/{projectId}/integrations/{installationId}/callback`.
Verify the Jira source at the relay. Qali expects its own signature format.

```json
{"installationId":"11111111-1111-4111-8111-111111111111","deliveryId":"22222222-2222-4222-8222-222222222222","issueKey":"APP-42"}
```

Send `Content-Type: application/json` and `Authorization: Qali-HMAC <timestamp>:<hex>`.
Use the same signing input as outbound events, with the separate relay key.
Use a unique delivery UUID and preserve it on retries. Limit the body to
4096 bytes. Qali checks freshness and signature before decoding, rejects
replays and fetches the authoritative issue state from Jira asynchronously.
No Jira token or browser cookie belongs in a notification.
