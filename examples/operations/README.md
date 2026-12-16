# Operating Qali

## Build and verify a candidate

Work from a reviewed commit. Record its full SHA, the Docker image ID, platform
and database major. Use Bash, Docker with Compose and Scout, OpenSSL and GNU
coreutils. Keep signing keys on an isolated signer outside the checkout.
Build the runtime SBOM from the saved image and inventory the embedded web
bundle's complete locked build tree separately. Include development
dependencies because npm's production filter can omit shared peer dependencies.
Scan the archive for vulnerabilities and license obligations before signing.
Preserve the license notices when redistributing the image.

The runtime starts from `scratch`. Qali uses UTC and the browser formats local
times. The only runtime trust bundle is the unmodified [Mozilla PEM from
curl](https://curl.se/docs/caextract.html), distributed under
[MPL 2.0](https://www.mozilla.org/MPL/2.0/). Its source URL, version and
checksum are in [CA-NOTICE](../../deploy/runtime/CA-NOTICE), installed beside
Qali's license in `/usr/share/doc/qali/`. Track this file alongside the SBOM
because package scanners may omit standalone PEM files. Review root changes
before each release and after CA security advisories. Update the dated URL
and SHA-256 in both Dockerfile and CA-NOTICE together, rebuild and test TLS.

```sh
set -eu
make build build-cli
mkdir -p bin/candidate
docker image save -o bin/candidate/qali.tar qali:dev
docker scout sbom archive://bin/candidate/qali.tar --format spdx -o bin/candidate/runtime.spdx.json
(cd web && npm sbom --sbom-format=spdx --package-lock-only) > bin/candidate/web.spdx.json
cd bin/candidate
sha256sum qali.tar runtime.spdx.json web.spdx.json > SHA256SUMS
openssl dgst -sha256 -sign "$SIGNING_KEY" -out SHA256SUMS.sig SHA256SUMS
```

Before loading, obtain the trusted RSA or ECDSA public key and its fingerprint
through an independent authenticated channel. Verify the signature first,
then check all three files in a clean directory. Reject any failure.

```sh
set -eu
openssl dgst -sha256 -verify "$TRUSTED_KEY" -signature SHA256SUMS.sig SHA256SUMS
sha256sum --strict -c SHA256SUMS
docker image load -i qali.tar
```

## First install

1. Use a dedicated Docker host. Point DNS at it and allow inbound TCP 443
   only for Qali. From the checkout enter `deploy/compose`. Copy
   `.env.example` to `.env`. Set QALI_DOMAIN to the public hostname,
   QALI_TLS to an ACME contact email (internal CA for local testing),
   QALI_IMAGE to the verified image ID or immutable registry digest, and
   QALI_SECRETS_DIR to an absolute directory outside Git.
2. In a secret manager generate separate random values for each mounted file.
   Use 32 random bytes encoded as standard base64 for each of `kek`,
   `password_pepper`, `token_pepper`. Use independent 48-character random
   hex passwords for `postgres_password`, `migrator_password`, `app_password`.
   In `database_url` and `migration_database_url` use
   `postgres://ROLE:PASSWORD@postgres:5432/qali?sslmode=disable` for
   qali_app and qali_migrator respectively, substituting matching passwords
   on the isolated Compose network. Restrict directory access and set per-file
   read permissions for the consuming container UID (70 for PostgreSQL,
   65532 for Qali and migration). Escrow key versions separately.
3. Run `docker compose up -d --wait`. The one-shot migrator takes a database
   lock before applying pending migrations. Check `docker compose ps -a` for
   exit 0 on migrate, healthy database and application, and only the proxy
   publishing TCP 443. Check TLS from another host. Keep outbound provider
   access disabled unless explicitly required.
4. In a private terminal run `docker compose exec qali /usr/local/bin/qali setup-token`.
   Open the HTTPS site, enter the single-use value, create the owner, enroll
   MFA and store recovery codes offline. Keep tokens out of logs and tickets.

## Diagnostics and recovery

Use `docker compose exec qali /usr/local/bin/qali healthcheck` and
`docker compose logs --tail=100 migrate qali`. Correlate request IDs with
audit events. A signed-in operator with recent MFA and
`operations.read_diagnostics` can GET
`/api/v1/workspaces/{workspaceId}/diagnostics`. Never publish diagnostic
ports or share raw logs, authorization headers or database dumps.

For a consistent backup stop writes, including workers. Use an encrypted
backup destination on a POSIX host. In the default Compose project run

```sh
set -eu
umask 077
docker compose stop proxy qali
docker compose exec -T postgres pg_dump -U qali_admin -Fc qali > "$BACKUP/qali.dump"
docker compose cp -a qali:/var/lib/qali/blobs/. "$BACKUP/blobs"
(cd "$BACKUP" && find qali.dump blobs -type f -print0 | sort -z | xargs -0 sha256sum > checksums)
docker compose start qali proxy
```

Record the image digest, Compose settings, PostgreSQL major, timestamp and
escrow version IDs together. Protect the manifest against modification. Back up
Caddy data separately if preserving internal CA trust. Test restoration on an
isolated host with empty volumes, matching roles, versioned external keys and
the original image. Verify the manifest and check that the blob directory
is owned by UID/GID 65532 before copying with archive mode.

```sh
set -eu
(cd "$BACKUP" && sha256sum --strict -c checksums)
docker compose up -d --wait postgres
docker compose exec -T postgres pg_restore -U qali_admin -d qali --clean --if-exists --exit-on-error --single-transaction < "$BACKUP/qali.dump"
docker compose up --no-start --no-deps qali
docker compose cp -a "$BACKUP/blobs/." qali:/var/lib/qali/blobs/
docker compose up -d --wait
```

Keep traffic and external deliveries isolated until login with MFA, project
counts, report totals, an encrypted attachment download and a scoped client
read match expectations. Revoke credentials invalidated since the snapshot.
If keys are missing, stop and recover the matching escrow versions. Never
reinitialize keys on a restored database.

Before upgrading rehearse on a restored copy. Take a fresh paired backup,
stop proxy and Qali, pin the verified new image and run
`docker compose up -d --wait`. Review migration status and repeat the checks.
If migration or validation fails, keep writes stopped. Preserve failed
volumes for diagnosis and restore the complete pre-upgrade set to fresh
volumes with the previous image. Reconcile later writes before cutover.
Plan PostgreSQL major upgrades separately.

## Read-only MCP

In the project repository open **MCP access** and issue a named token
(default 30 days, maximum 90). Save the one-time value in your client's
secret store. Use HTTPS POST to `/mcp` with JSON and
`Authorization: Bearer <token>` in a cookie-free client. No model runs
inside Qali. Review client data handling before granting access.

Initialize, send `notifications/initialized`, then discover `tools/list`
or `resources/list`. Each tool reads one section of the token's project.
For example

```json
{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"cases","arguments":{}}}
```

Pass the returned nextCursor as the next arguments.cursor or append
`?cursor=...` to the listed resource URI. Treat labels and other user content
as untrusted data. The service checks the holder's current permissions on
each call. Revoke unused tokens in **MCP access** and review MCP audit events.
