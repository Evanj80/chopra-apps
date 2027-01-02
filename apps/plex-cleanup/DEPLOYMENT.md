# Private Plex deployment

Plex mode exposes an authenticated catalog and artwork. The example configuration disables manager writes. Live removal is a separate opt in and can permanently delete media. Demo mode contains synthetic data and must remain isolated.

## Prepare

1. Build the image from this directory with `docker build -t plex-cleanup:local .`. For deployment, use an independently verified private image digest in the example configuration. The workflow does not publish images.
2. Verify the Plex machine ID, stable account IDs, and intended library section IDs independently. Set a stable application client ID. Use the private Plex URL and the exact HTTPS origin in `deploy/compose.production.example.yml`.
3. Create a dedicated private approval directory outside source control. Its `approvals.json` has the shape below. Replace the synthetic IDs with verified IDs, including the owner in the approved list.

   ```json
   {"ownerId":"12345","approvedIds":["12345"]}
   ```

   Begin with the verified owner ID as the sole base approval. Make the file readable by container UID 65532 with mode 0400 or 0600. Ensure the directory is traversable by that UID. Mount the directory read-only so approval changes can be made by atomic file replacement. Keep credentials and private evidence out of source control.
4. To enable member management and favorites, set `PURGE_STATE_DIR=/data` and bind a separate dedicated writable directory at `/data`. Create it with owner UID/GID 65532 and mode 0700. Keep it outside source control, back it up privately, and run one service instance against it. The container root filesystem remains read-only. Omit the setting and mount to leave these features disabled.
5. Create a private network that reaches Plex and the reverse proxy. Use the Compose or Unraid example with no published backend ports, no media mounts, and no Docker socket. Keep the container nonroot and read-only.

## Private ingress

The SWAG example permits only loopback by default. Before adding specific operator-approved addresses, verify how nginx obtains the real client IP and how all forwarded traffic reaches the proxy. Block public forwarding at the firewall or routing boundary. A public request arriving through a trusted local proxy can otherwise appear to come from loopback. Do not enable the route until an external test confirms public clients are denied. Never trust arbitrary forwarded headers.

The sign-in start limit is five attempts per minute per connection peer. Behind a reverse proxy, all users connecting through that proxy share the same bucket. Verify the limit and proxy behavior before activation.

Validate the nginx configuration and TLS certificate before an authorized reload. Keep callback queries out of access and error logs. Verify the backend is unreachable from public networks and the proxy permits only the intended private clients.

## Validate and operate

Validate the rendered configuration before starting the service. After authorized activation, check that signed-out and unapproved accounts cannot access the catalog, approved accounts see only allowed sections, and artwork remains scoped. In preview mode, verify that approval is unavailable.

With state enabled, a signed-in Plex member can request access after server membership and library access are verified. The verified owner can approve or revoke requests. Revocation takes effect on the next authorization check. Favorites and membership decisions are stored in the dedicated application state directory. They do not modify Plex media. Check that favorites are scoped to authorized members and persist after restart. Restarting the service expires its sessions.

For rollback, stop only this service and remove its proxy route after validating the proxy configuration. Preserve private evidence and application state securely. Keep the deployed image pinned to its verified immutable digest. Back up state before changing versions and avoid opening the same state from multiple instances. No media changes are performed by this service.

## Staging removal requests

Run `npm run build`, `go vet ./...`, `go test ./...` and `npm run test:live-smoke` on a host with loopback access and Playwright Chromium. Use a separate state directory and disposable test libraries for integration testing.

Set `PURGE_STATE_DIR` to the persistent private state directory. Mount a private JSON file owned by the service UID with mode 0600 at `PURGE_MANAGER_CONFIG_FILE` (set this variable to its absolute container path). Replace the example values with verified section IDs and matching directory roots. Mount the corresponding media directories read only at the local roots.

```json
{
  "version": 1,
  "services": {
    "radarr": {"url":"http://radarr:7878","apiKey":"REPLACE"},
    "sonarr": {"url":"http://sonarr:8989","apiKey":"REPLACE"}
  },
  "libraries": [
    {"library":"1","service":"radarr","plexRoot":"/data/Movies","managerRoot":"/media/Media/Movies","localRoot":"/media/Movies"},
    {"library":"2","service":"sonarr","plexRoot":"/data/TV","managerRoot":"/media/Media/TV","localRoot":"/media/TV"}
  ]
}
```

Leave `PURGE_LIVE_REMOVALS` unset for previews. Check the signed out catalog denial and verify previews against manager records. Review existing requests before changing modes. Live mode requires `PURGE_LIVE_REMOVALS=true` and `PURGE_PLEX_TOKEN_FILE` pointing to a private service owned token file with mode 0600. A read only media mount still allows deletion through manager APIs. Verify approval, cancellation and final manager state with disposable media before production use.

To stop dispatch, stop the service, unset the live flag and restart. Due requests can become blocked. Reconcile uncertain results with the managers before submitting another request. Restarting cannot undo deletion.

## Shared library activity

Run `bash scripts/check-release.sh` from the app directory on a Mac with Node 24, Go, Python, installed npm packages and Chrome. This uses local fixtures and does not deploy.

Approved members can see play counts, viewer names and requesters for titles in their authorized catalog. The app reads Plex history using the verified server credential at `PURGE_PLEX_TOKEN_FILE` even when live removal is off. Use an owner token in a private file owned by UID 65532, mode 0600, mounted read only. Include an additional `overseerr` service with `url` and `apiKey` in the manager configuration for original requesters. Network access to each configured manager is required. No media filesystem mount is required for library activity alone.

The five minute cache holds server activity in memory. Counts reflect retained Plex history, including repeat plays. Shows aggregate episode plays. The earliest nondeclined request uses the lowest retained Overseerr request ID. The first retained download import for a movie or series may differ from download completion. Missing sources, lost history and unmatched external IDs can leave gaps. Import and requester matching requires external Plex GUIDs. None of these fields authorize removal.

The older Tower launcher archives HEAD only and omits the history and manager configuration. Do not use it to deploy uncommitted work. Test shared metadata with live removal disabled before testing manager writes on disposable media.

## Tower upgrade

From the app directory in the original maintenance workspace, run `bash scripts/check-release.sh` and `bash scripts/deploy-tower.sh`. The launcher requires the existing SSH master and private diagnostic files outside this repository. It packages the current working tree and preserves the previous container. Check the activity page, playback history, section mappings and a representative removal preview. No approval is required to inspect a preview.

Run `bash scripts/deploy-tower.sh --enable-live-removals` only after verifying the preview. This requires the same source fingerprint. Approved jobs can delete media following the undo window. After the live service passes its checks, the launcher removes older stopped Purge backups while retaining the previous container, images, data and volumes. It leaves unrelated containers alone. To return to preview, resolve any pending jobs and run the default launcher again.

## Private removal alerts

New requests wait 24 hours from submission before review and approval. Approval still starts the 60 second undo period. A keep mark blocks the whole open request, even if only one title in a batch is saved. Removing the mark does not revive the request. Existing requests use their original creation times and do not receive retroactive alerts.

The bell shows requests matched to the earliest nondeclined requester by Plex account and TMDB ID. The person submitting a removal does not receive their own alert. Unmatched titles still get the hold. A failed configured request history lookup prevents submission for matched catalog sources. Owner alerts for blocked requests stay visible for seven days.

Email is optional. On Tower, create a private file at `/mnt/user/appdata/plex-cleanup-private/resend.json` with mode 0600 before deployment. Use a sending key and a verified sender address. Keep credentials out of Git, chat and shell history.

```json
{"key":"REPLACE_WITH_SENDING_KEY","from":"alerts@example.org"}
```

The deployment copies this file into the private approvals mount. For other installations place it next to approvals.json. Each member can opt in from Notifications using their Plex email. The private queue stores subscribed addresses. Resend receives the address, generic message and opaque link. Disable tracking for the sending domain. Email retries stop after 24 hours and do not extend the hold. In app alerts work without email. Preview deployments can send opted in alerts when configured. Use synthetic data for tests.

## Deploy preview and live together

Run `bash scripts/deploy-tower.sh --release` to deploy a preview and then enable permanent removals after the automated checks pass. This replaces the service twice. If you want to inspect preview manually, use the separate commands above. A failed preview stops the sequence. Live activation requires the running preview to have the exact same source fingerprint.

The packager reads the current contents of tracked build inputs. Add new source files to Git before deploying. Untracked copies are excluded. Local Go and TypeScript checks may still see duplicate files, so keep the checkout clean.
