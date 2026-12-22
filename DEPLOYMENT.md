# ChopraChat and ChopraShare on Unraid

This preparation kit does not change a live deployment. Verify the target host and each ingress path at install time. Never put a real password, GHCR token, TURN key or private certificate in this directory. Run the preflight before pulling anything on Unraid.

| Public name | App path | Docker target | Mode |
|---|---|---|---|
| chat.evanchopra.com | /chat/ | choprachat:8080 | chat |
| share.evanchopra.com | /share/ | choprashare:8080 | share |

Each name has its own authentication sessions, signaling rooms and browser origin. The same non-root image runs twice on the existing user-defined bridge `proxynet`. SWAG serves versioned files extracted from that image, checks authorization via an internal subrequest, and proxies the app-specific API. Neither container needs published host ports, the Docker socket, privileged mode or persistent message or file volumes. The server sees the site password during login and transient WebRTC setup metadata. Peers exchange encrypted application data independently.

## Prepare a release on the Mac

1. The [workflow](.github/workflows/ci.yml) tests main and pull requests. Only a version tag pushed to the original repository can publish Linux AMD64 and ARM64 images. The workflow checks that the existing GHCR package is private before and after pushing. GitHub has no credentials for Unraid. For a self-hosted build, use `scripts/build.sh` and replace the example registry, image references and hostnames with your own.
2. Run `scripts/build.sh`, `npm run test:containers`, `npm run test:late-join` and `npm run test:containers:large` locally, in sequence. For a relay deployment also run `scripts/test-turn.sh`. The test proxy binds only to loopback and uses a short-lived self-signed certificate. The harness first verifies the certificate with curl, then allows the local test certificate in disposable browser profiles. Never disable certificate checks on the deployment.
3. At the exact release commit, use `scripts/bundle.sh sha256:…` with the full image index digest from the successful publish summary. Start in a clean build directory or move your previous `.build/chopra-unraid` to a backup first. The resulting `.build/chopra-unraid.tar.gz` contains two digest-pinned XML templates, proxy files, a TURN example, this runbook, `image.txt` and `extract.sh`. Verify the digest independently before pulling. Transfer the kit privately to a non-web directory. The source templates are examples with a version tag. Install the generated digest-pinned copies.

## Read-only preflight on the server

- Confirm server identity, OS, architecture, current LAN address and Docker engine. Check array and cache free space, appdata share policy, mover behavior, minimum free space and Docker image filesystem headroom. Allow room for the previous release and two site directories. Stop if constrained. Do not prune unrelated images.
- Review `docker ps`, `docker network inspect proxynet`, SWAG mappings and the effective Nginx includes. Confirm Nginx supports `auth_request`, Docker DNS works on the bridge and the selected hostnames are unique. Do not touch the media VPN namespace or create a network named `container:binhex-delugevpn`.
- Verify the actual certificate inside SWAG covers both hostnames, its expiration and the most recent successful renewal. Confirm DNS, proxies, any tunnel, WAN reachability, CGNAT, IPv6 rules and router forwarding. The previously observed host mappings 180→80 and 1443→443 are clues only. Do not assume a direct public route or reuse an old LAN IP.
- Record baseline HTTPS checks for existing sites. Back up affected templates, proxy configuration and DNS settings to a restricted location outside all web roots and active Nginx includes. Keep previous image digests and release symlink targets. Do not include secret values in diagnostic output.

## Stage privately after preflight

Use the following commands only on the intended host, from the unpacked release kit, after verifying all paths and permissions. The assumed SWAG mount is `/mnt/user/appdata/swag` at `/config`. Verify the existing proxy include convention first. Use a [classic token with only read:packages](https://docs.github.com/en/packages/working-with-a-github-packages-registry/working-with-the-container-registry) belonging to an account with package access. Use a temporary private Docker client config in RAM if no credential helper is installed. Remove the temporary login after pulling. Keep auto-pull disabled until the credential flow is verified.

```bash
image=$(cat image.txt)
# Authenticate interactively via a protected terminal. Paste the token at the password prompt.
docker login ghcr.io -u Evanj80
docker pull "$image"
docker image inspect "$image" --format '{{.Architecture}} {{.Config.User}}'
```

Choose a fresh high-entropy shared password before public exposure. Use separate passwords for testing and production. From a trusted terminal run `scripts/password.sh` on the build machine. Transfer only `secrets/password.hash` privately. Store it outside the web root at `/mnt/user/appdata/chopra-apps/secrets/password.hash`, owner 65532, mode 0400. Restrict the parent directory and disable SMB exports. Password hashes also need protection against offline guessing. Rotation requires replacing this file and recreating both containers to remount it and invalidate existing login cookies. Already connected WebRTC peers may continue until they disconnect.

```bash
swag=/mnt/user/appdata/swag
version=$(cut -d: -f2 image.txt)  # digest suffix in this kit
mkdir -p "$swag/chopra"
for app in chat share; do
  site="$swag/chopra/$app"
  sh extract.sh "$image" "$site/$version" || exit 1
  ln -s "$version" "$site/current" || exit 1  # first install only
done
```

1. Install `unraid/my-choprachat.xml` and `unraid/my-choprashare.xml` in the verified Unraid user template directory, typically `/boot/config/plugins/dockerMan/templates-user/`. Use **Docker → Add Container** for each template. Check the network, pinned repository, exact origins, read-only credential mount and absence of port mappings. Ensure each service starts as UID 65532 with all capabilities dropped. Never select a media VPN network.
2. Copy `swag/routes.conf` to `$swag/chopra/routes.conf`. Place only the two `*.subdomain.conf` files in the active SWAG proxy include directory, normally `$swag/nginx/proxy-confs/`. Verify the TLS include, IPv6 listeners and Docker resolver against the local [SWAG configuration](https://docs.linuxserver.io/general/swag/). Site releases are outside the default web root. Keep them read-only for the web worker and inaccessible from default or wildcard sites.
3. Check `docker exec swag nginx -t`. Only on success run `docker exec swag nginx -s reload`. Check both names using temporary hostname overrides and proper SNI before public DNS changes. Each root should redirect to its own app. The sign-in page is public. Assets containing client logic, WASM, settings and pairing routes require authorization. The other app, lab and internal authorization route must be unavailable. Check a join after 150 seconds and expiry at three minutes. Each idle wait returns a fresh one-use continuation token after 60 seconds. The browser sends it in the next POST body. Each proxy needs headroom above 60 seconds. Keep the matching client and server versions together.
4. Check correct and wrong passwords, locking, code, link and QR join, cross-app rejection, matching safety numbers, verification QR scanning, encrypted chat, delivery, simultaneous transfers, cancellation and post-restart login invalidation. Check the actual proxy, Docker, monitoring, firewall, relay and upstream logs with synthetic markers. This config suppresses per-site access and error output. Global errors, network metadata and upstream retention still require review. Keep existing sites' protections intact.
5. Test from two physical devices on the LAN, then separate networks including cellular. Check actual TLS chains and renewal, transport path, large file integrity, disconnect and all existing sites. Only publish after the privacy and reachability checks succeed.

## Cloudflare with direct WebRTC

1. Remove guest access to deployment paths and credentials. Confirm the server clock is synchronized and SWAG presents a trusted wildcard or exact-name certificate for each new name. Check that a known HTTPS request reaches the correct SWAG instance before adding DNS.
2. For these hosts only, use a [Configuration Rule](https://developers.cloudflare.com/rules/configuration-rules/settings/) with Strict SSL, bypass cache, disable script rewriting and redirect HTTP to HTTPS at the edge. Scope the host match to `http.host in {"chat.evanchopra.com" "share.evanchopra.com"}`. The [edge proxy read timeout](https://developers.cloudflare.com/fundamentals/reference/connection-limits/) can be shorter than the full invitation lifetime. Test delayed pairing through the real proxy.
3. Once the origin checks pass, add proxied CNAMEs for `chat` and `share` to the existing SWAG origin name. Confirm that it points to SWAG before using the apex as the target. Do not expose port 8080. Check the correct login page, no-store responses and protected assets on a separate network. The edge can see login and signaling requests and can modify served code. Document that trust boundary.
4. Leave `TURN_URLS` empty for direct WebRTC. Test actual networks. Some peers cannot connect across restrictive NATs or firewalls. The file payload does not go through the HTTP proxy.

## Direct connections

Leave `TURN_URLS` empty for direct-only sessions. To discover addresses across networks, set `STUN_URLS` in both apps to a comma-separated list of `stun:hostname:port` values. It is empty by default. The STUN operator sees the client's public IP and port. The pairing server exchanges connection details, including network candidates. Neither carries chat or file contents. No port forwarding to the app or a local relay is required for outbound STUN. If no direct path works, pairing fails.

For a local opt-in test, run `STUN_URLS=stun:your-host:3478 node tests/run.mjs direct` with an approved STUN host. The test uses Chrome and Firefox, synthetic data and temporary credentials. Add `PUBLIC_ONLY=one` or `PUBLIC_ONLY=1` to omit host candidates from one or both browsers during signaling. A public-only test behind one router may require NAT hairpinning. Test a separate cellular device before drawing conclusions about internet reachability.

## Optional TURN fallback

Direct WebRTC is the default. [TURN](https://webrtc.org/getting-started/turn-server) can relay encrypted traffic when direct connections fail. It can observe endpoints, timing and volume. No external STUN or TURN service is enabled by default.

- Review `turn/turnserver.conf.example` for the actual public IP, network interfaces, relay ports, firewall, bandwidth and quotas. Host coturn on an isolated reachable endpoint. The example is IPv4 and UDP relay only, with UDP/TCP client listeners on 3478 and UDP relay ports 49160–49259. It does not configure TURN over TLS. A normal SWAG HTTP route cannot relay this traffic. Prefer an isolated host or network and explicitly block access to private networks and host services. Never enable loopback peers in production.
- Generate a random secret of at least 32 bytes privately. Add it as `static-auth-secret` in a protected copy of the config. Mount the same value as a read-only file at `/run/secrets/turn.key` in each app. Set `TURN_URLS` to a comma-separated list such as `turn:turn.evanchopra.com:3478?transport=udp,turn:turn.evanchopra.com:3478?transport=tcp` only once the relay has been verified. Recreate the two apps. Authenticated browsers receive random, two-hour TURN credentials. Long sessions may require re-pairing. Keep relay storage temporary and verify its logging and quotas.
- The local TURN smoke test uses only synthetic coturn clients on an isolated loopback network. Separately require an authenticated browser-to-browser test over a forced relay before promising internet connectivity.

## Update and rollback

Drain pending invitations and let transfers finish. Stage the new digest in a new release directory. Record each old image, XML template, proxy include and symlink target. Change the selected container to the new pinned image and switch its matching static files using a temporary symlink and `mv -Tf` in the same directory. Keep the previous directory and image available. Test the new version and compare both browsers’ safety numbers. Revalidate and reload Nginx only if needed.

For rollback, put the old image digest and template back, restore the matching site symlink and previous proxy files, run the Nginx check, then reload if necessary. Confirm both apps and existing sites. For first-install removal withdraw only the new ingress rules and DNS records, remove only the new site includes after backing them up, and stop only these containers. No conversation database needs migration or recovery.
