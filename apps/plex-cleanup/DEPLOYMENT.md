# Private read-only deployment

Plex mode exposes an authenticated catalog and artwork. It cannot delete media or write to managers. Demo mode contains synthetic data and must remain isolated.

## Prepare

1. Build the image from this directory with `docker build -t plex-cleanup:local .`. For deployment, use an independently verified private image digest in the example configuration. The workflow does not publish images.
2. Verify the Plex machine ID, stable account IDs, and intended library section IDs independently. Set a stable application client ID. Use the private Plex URL and the exact HTTPS origin in `deploy/compose.production.example.yml`.
3. Create a dedicated private approval directory outside source control. Its `approvals.json` has the shape below. Replace the synthetic IDs with verified IDs, including the owner in the approved list.

   ```json
   {"ownerId":"12345","approvedIds":["12345","67890"]}
   ```

   Make the file readable by container UID 65532 with mode 0400 or 0600. Ensure the directory is traversable by that UID. Mount the directory read-only so approval changes can be made by atomic file replacement. Keep credentials and private evidence out of source control.
4. Create a private network that reaches Plex and the reverse proxy. Use the Compose or Unraid example with no published backend ports, no media mounts, and no Docker socket. Keep the container nonroot and read-only.

## Private ingress

The SWAG example permits only loopback by default. Before adding specific operator-approved addresses, verify how nginx obtains the real client IP and how all forwarded traffic reaches the proxy. Block public forwarding at the firewall or routing boundary. A public request arriving through a trusted local proxy can otherwise appear to come from loopback. Do not enable the route until an external test confirms public clients are denied. Never trust arbitrary forwarded headers.

The sign-in start limit is five attempts per minute per connection peer. Behind a reverse proxy, all users connecting through that proxy share the same bucket. Verify the limit and proxy behavior before activation.

Validate the nginx configuration and TLS certificate before an authorized reload. Keep callback queries out of access and error logs. Verify the backend is unreachable from public networks and the proxy permits only the intended private clients.

## Validate and operate

Validate the rendered configuration before starting the service. After authorized activation, check that signed-out and unapproved accounts cannot access the catalog, approved accounts see only allowed sections, and artwork remains scoped. Confirm mutation endpoints are unavailable. Remove an account from the approval file to verify revocation on its next check. Restarting the service expires its sessions.

For rollback, stop only this service and remove its proxy route after validating the proxy configuration. Preserve private evidence securely. No media changes are performed by this service.
