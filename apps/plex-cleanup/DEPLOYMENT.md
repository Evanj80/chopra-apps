# Private read-only deployment

Plex mode exposes an authenticated catalog and artwork. It cannot delete media or write to managers. Demo mode contains synthetic data and must remain isolated.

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

Validate the rendered configuration before starting the service. After authorized activation, check that signed-out and unapproved accounts cannot access the catalog, approved accounts see only allowed sections, and artwork remains scoped. Confirm media and manager mutation endpoints are unavailable.

With state enabled, a signed-in Plex member can request access after server membership and library access are verified. The verified owner can approve or revoke requests. Revocation takes effect on the next authorization check. Favorites and membership decisions are stored in the dedicated application state directory. They do not modify Plex media. Check that favorites are scoped to authorized members and persist after restart. Restarting the service expires its sessions.

For rollback, stop only this service and remove its proxy route after validating the proxy configuration. Preserve private evidence and application state securely. Keep the deployed image pinned to its verified immutable digest. Back up state before changing versions and avoid opening the same state from multiple instances. No media changes are performed by this service.
