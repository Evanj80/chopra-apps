# Plex Cleanup

A standalone Go service with an embedded React interface. Local demo mode uses synthetic fixtures and SQLite. Plex mode provides authenticated, read-only catalog and artwork access. Manager writes default to disabled. Enabling live removal allows approved requests to delete media through Radarr and Sonarr. Demo sign-in is simulated and must never be exposed publicly.

## Insights and removal previews

Insights counts movies and series in the signed in member’s library. Series include episode plays. Viewer totals count distinct accounts across the authorized catalog. The storage figure is the sum of reported media sizes. Shared files can make it differ from physical disk usage.

The 90 day view requires a known first import date and zero recorded plays. Requests are grouped by title and ranked by request count, then by fewest plays. Personal viewing uses the member’s Plex history. My requests includes nondeclined Overseerr requests linked to the member’s Plex account and matched to a current title. Missing names appear as “Name unavailable.”

The first removal estimate can use a catalog snapshot up to five minutes old. Canceling the preview submits nothing. Submission refreshes the catalog, and review, approval and execution recheck the removal scope.

## Local development

Requirements are Go 1.26.12 with CGO support, a C compiler, SQLite development headers and library, and Node.js 24 with npm. On Linux install the equivalent of `build-essential libsqlite3-dev`. macOS provides SQLite headers and libraries with the command line tools.

```sh
npm ci --ignore-scripts
npm run build
go test ./...
PURGE_MODE=demo go run .
```

Open [http://127.0.0.1:8788](http://127.0.0.1:8788). The default bind address is loopback. Set `PURGE_DB` to choose the SQLite file and `PURGE_ADDR` to change the listen address. Keep the fixture service on loopback. The default database is `./data/purge.db`. Use a separate temporary database for each test run.

Rebuild the interface before rebuilding or testing the service because Go embeds `dist/`. Demo mode uses a single process and one durable database. Do not run multiple instances against the same state. Demo sign-in and removal actions are synthetic. For real Plex access, follow [DEPLOYMENT.md](DEPLOYMENT.md) separately. Keep live removal disabled until the manager mappings and approval workflow have been tested with disposable media.

## Local browser smoke test

The smoke script requires Playwright and Chromium or Firefox. Set `PURGE_BROWSER=firefox` to select Firefox. It accepts `PLAYWRIGHT_MODULE` as an absolute path to an installed Playwright package and `CHROME_EXECUTABLE` as an optional browser executable. Start the fixture service first, then run

```sh
node scripts/smoke.mjs
```

`PURGE_SMOKE_URL` may select a different loopback HTTP address. `PURGE_SCREENSHOT_DIR` selects the screenshot directory, which defaults to the system temporary directory. The test creates and cancels a synthetic pending action. It blocks requests to other origins.

## Isolated container rehearsal

From this directory, build the image with `docker build -t plex-cleanup:local .`. The example at `deploy/compose.example.yml` uses a nonroot process, a read-only root filesystem, dropped capabilities, resource limits and a dedicated state volume. Its internal network has no published ports. The container enables `PURGE_DEMO_NETWORK=1` to permit a non-loopback bind inside this isolated network. Keep that setting off for ordinary local runs. It is intentionally inaccessible from the public internet. Do not attach public ingress or real media services to this fixture image.

The Dockerfile builds the frontend and embeds it in the Go binary. CGO requires the matching SQLite runtime library, included in the image. Build on the target platform or use a builder with target-platform emulation. The base image digest is inherited from the surrounding project's pinned Go build image. The Alpine package repositories supply the build tools and SQLite libraries, so the build is not fully reproducible without a separately pinned package snapshot.

## Read-only deployment preflight

```sh
python3 scripts/preflight.py deploy/topology.example.json
python3 -B -m unittest discover -s scripts -p 'test_*.py'
```

The example deliberately reports items for review and exits with status 1. Supply a sanitized JSON manifest with the same shape to check declared topology and evidence. Only use the aliases `isolated` and `private` for networks. Do not add addresses, credentials, hostnames, identities or media paths. The command checks declarations and local executable availability. It never contacts a service, reads secrets, changes configuration or verifies live connectivity. A passing result does not establish production readiness.

## Release and operations boundaries

The dedicated workflow builds and tests pull requests and pushes. It does not publish images. Any future release must use the `plex-cleanup-vX.Y.Z` prefix and a verified private registry, record immutable image digests and keep private evidence outside source control.

Before any read-only deployment, independently verify Plex identity and membership, library scope, network isolation and private proxy behavior. Keep private configuration in restricted server-side files. Do not mount media, the Docker socket or broad host directories. Live manager writes and media removal are unavailable.

For an authorized update, verify the replacement image digest and configuration. Back up private configuration and any demo state as appropriate. Follow [DEPLOYMENT.md](DEPLOYMENT.md) for read-only activation and rollback.

## Matching boundary

`internal/catalog` provides a pure matching function for trusted synthetic evidence. It requires an explicitly allowed library and service, contained paths under separately configured roots, matching stable external IDs and sizes, unique manager file IDs, and exact episode scope for shared files. Hard links require explicit evidence that other links are safe.

The live executor rechecks manager inventory, file identity and review permissions. Keep live removal disabled until you verify the mappings. A read only mount does not prevent manager API calls from deleting files.

## Private Plex deployment

The production image defaults to `PURGE_MODE=plex`. Catalog requests use the signed in member’s Plex token. Shared history and live execution use a separate server credential. See [deployment instructions](DEPLOYMENT.md) for the distinction between preview and live mode. The container never needs the Docker socket.

The approval file contains stable account IDs, with the owner ID separately configured. Keep it outside source control in a dedicated directory mounted read-only. Restrict the file to the service user. Mounting the directory allows atomic file replacement during revocation.

`deploy/compose.production.example.yml` illustrates a private network with no published backend ports. The example requires a verified private image digest, private network, origin, Plex server identity and section allowlist. The SWAG example permits loopback only. Verify real client IP handling, firewall policy, DNS, certificate renewal, and private routing before adding specific approved addresses. Block public forwarding at the firewall or routing boundary, since a local proxy can make public traffic appear to come from loopback. The Unraid template requires the same private network and read-only approval-file mount. None of these examples activates a service.

### Approval file

Create a private JSON file outside source control with stable numeric Plex account IDs, for example

```json
{"ownerId":"12345","approvedIds":["12345","67890"]}
```

Replace the example IDs with verified account IDs. Include the owner in `approvedIds` to grant access. Set file permissions to `0600` or `0400`, make it readable by the container service user, and mount it read-only at `PURGE_APPROVAL_FILE`. Edit the host file to approve or revoke access. Membership and library access are checked against Plex, and removal from the whitelist invalidates an existing approved session on its next check. Restarting the service also expires all sessions.

For an isolated synthetic browser preview, build the frontend and run

```sh
npm run build
PURGE_UIVERIFY=1 go test -tags uiverify -run '^TestBrowserPreview$' -v -timeout 6m .
```

Open [http://127.0.0.1:18793](http://127.0.0.1:18793). The test listens for five minutes, uses only in-process synthetic Plex responses and generated artwork, and is excluded from normal builds and Docker. It does not authenticate real users.

The image runs as UID/GID 65532. Ensure the mounted approval file has the ownership and restrictive permissions required by the authentication service. Use the manually invoked `scripts/inspect-container.sh plex-cleanup` for a read-only host check of container state, health status, network names and mount destinations. It does not print environment variables, host mount sources or logs. It requires authorized access to the host's Docker CLI.

The isolated demo compose example explicitly selects demo mode and opts in to a non-loopback container bind. Never attach it to public ingress or real services. No deployment, registry publication, or live integration validation is performed by the examples.

For a manually authorized topology review, run `scripts/inspect-topology.sh CONTAINER [CONTAINER ...]` on the Docker host. It reports network modes, port numbers and binding counts, health and selected mount destinations. It omits environment variables, host paths, addresses and logs. The script makes no changes. The SWAG example disables access and error logs for this server because callback queries contain sensitive state.
