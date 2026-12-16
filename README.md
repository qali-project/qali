# Qali

Qali is an open-source, self-hosted test management platform for teams that
want to keep manual and automated testing in one place without depending on a
proprietary cloud service.

> [!IMPORTANT]
> Qali is under active development and does not have a stable release yet. It
> is not ready for production use. Installation packages and supported upgrade
> instructions will be published with the first release.

See [Publishing CI results](examples/ci/README.md) for the JUnit and JSON CLI and pipeline examples.

See [Project integrations](examples/integrations/README.md) for signed webhooks and Jira Cloud.

See the [operator runbook](examples/operations/README.md) for installation, recovery, image verification and read-only MCP access.

## What Qali is for

Qali is designed to help a team:

- organize projects, test suites, and versioned test cases;
- plan and perform manual test runs;
- collect automated test results from CI pipelines;
- attach evidence and connect failed results to defects;
- understand test progress and release readiness;
- control access with workspace and project roles;
- keep its testing data on infrastructure it operates.

## Test repository

Open **Projects**, create a project, then choose **Repository**. Organize cases
in nested suites or keep them at the project root. A draft needs a title and
one step; complete each step's action and expected result before marking it
ready. Descriptions, preconditions and steps use plain text.

Search cases by text, status, tag or suite. Each saved change retains an
immutable revision under **History**; restoring a version creates a new
revision. **Deleted cases** and **Deleted suites** let authorized users restore
assets. A suite must be empty before deletion; restore its parent first.
Archived projects remain readable and reject repository changes. Administrators
can restore deleted projects from **Projects → Deleted projects**.

Testers can create and edit cases, and delete or restore their own assets.
Project settings remain restricted to administrators. If someone changes an
item while you edit it, Qali preserves your form and asks you to reload before
saving again.

## Case attachments

Save a case, then use **Attachments** to upload PNG, JPEG, PDF, TXT, LOG or CSV
evidence. Save pending case edits before adding or removing files. Downloads
require current project access and are served as files, without inline preview.

Each attachment change creates a case revision. Removing a file from the current
case keeps it while retained history references it and does not release its
storage quota. Unreferenced, unfinished uploads are cleaned up after 24 hours.

Files are encrypted in the private `encrypted_blobs` Compose volume. Back up
this volume, PostgreSQL and the mounted encryption key together. Defaults are
10 MiB per file and 1 GiB per workspace, including retained and pending files.
Set `QALI_ATTACHMENT_MAX_BYTES` (up to 64 MiB) and
`QALI_ATTACHMENT_QUOTA_BYTES` in bytes before starting Compose to change limits.
Native development can set `QALI_BLOB_DIR`; production storage uses an absolute
path on a private writable volume outside the web root.

## Deployment model

Qali is built for straightforward self-hosting. The default deployment uses
Docker Compose and consists of:

- Qali, serving the web interface and API;
- PostgreSQL;
- a reverse proxy providing HTTPS.

Only the HTTPS endpoint is exposed by default. The application and database
remain on private container networks.

### Optional OpenID Connect sign-in

Qali supports one discovery-based OpenID Connect provider per installation.
Owners configure it under **Security** in the primary workspace, copy the
displayed redirect URI to the provider, and complete **Verify provider**.
Accounts can link a provider from **Account**, or use a verified email matching
an existing account. New accounts require an invitation.

Outbound provider access is opt-in. Add the override to every Compose command:

```sh
docker compose -f deploy/compose/compose.yaml -f deploy/compose/compose.oidc.yaml up -d
```

The override gives outbound access only to Qali. PostgreSQL stays isolated;
only HTTPS port 443 is published. Issuer and provider endpoints require HTTPS
and public addresses by default. For a private, self-hosted issuer, explicitly
set `QALI_OIDC_ALLOW_PRIVATE_ISSUER=true` before starting Compose. This permits
private addresses only for the configured issuer hostname. The container must
trust the issuer's TLS certificate.

After verification, an Owner or Workspace Administrator can disable ordinary
password sign-in. Owners retain emergency password **and Qali TOTP** access;
keep an Owner password and authenticator available during provider outages.
Provider sign-in also preserves Qali's MFA requirements. Changing provider
credentials resets verification and re-enables password sign-in. Removing or
changing the issuer is refused while active linked accounts have no password.

## Security

Qali is designed around workspace isolation, least-privilege access, protected
credentials, auditable administrative actions, and encrypted sensitive data.

Please report suspected vulnerabilities privately through GitHub's private
vulnerability reporting feature. Do not open a public issue or pull request for
a suspected security problem. See the [security policy](SECURITY.md) for
details.

## Releases

There are no supported Qali releases yet. When the first release is available,
this repository will provide versioned container images, installation
instructions, checksums, and upgrade guidance.

Watch the repository or follow its
[Releases](https://github.com/qali-project/qali/releases) page to receive release
updates.

## License

Qali is licensed under the [Apache License 2.0](LICENSE).

