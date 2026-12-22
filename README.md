# Torrentor

Torrentor downloads torrents and serves their files through a browser interface and an HTTP API.

## Run Torrentor

Set `TORRENTOR_ADMIN_PASSWORD` in a private environment file outside the repository. For HTTPS deployments,
keep `TORRENTOR_SECURE_COOKIES=true`. Set `TORRENTOR_SECURE_COOKIES=false` for direct local HTTP use only.

From the repository root, run `docker compose --env-file "$TORRENTOR_ENV_FILE" up --build` with
`TORRENTOR_ENV_FILE` set to the private file path. Compose uses loopback port 8080 by default. Set
`TORRENTOR_HTTP_PORT` to change the host port. Sign in with a nickname and the shared password. All signed-in
users have admin access. Nicknames are case-insensitive and identify saved preferences. Anyone with the shared
password can reuse a nickname. Sessions last seven days and are accepted only while the password that issued
them is configured.

The `torrentor-data` volume keeps downloads, unpacked media and the SQLite profile and session database
across container replacements. Run `docker compose down` to stop the service and keep the volume.

## Reverse proxy

For a path-based mount, set `TORRENTOR_BASE_PATH` to a single lowercase path segment, such as `/torrentor`.
Forward the original path and Host header over the loopback upstream. Open the mount with a trailing slash.
The mount scopes the session cookie to the app path. Use HTTPS with secure cookies. Probe `/healthz` on the
upstream for liveness, regardless of the mount path.

Forward WebSocket upgrades for `/rooms/<room>/sync` and both Watch and guest routes ending in
`/playback/segments`. Watch can fetch up to four HLS video segments in parallel over these connections.
If a connection fails, playback falls back to HTTP. Downloads always serve the original files.
With nginx, use HTTP/1.1 upstream and forward the `Upgrade` and `Connection` headers as described in the
[nginx WebSocket documentation](https://nginx.org/en/docs/http/websocket.html).

## Watch Together

Open a downloaded video and choose **Watch together** once the player is ready. Copy the invite link.
Guests enter a nickname and can play that room's video. The host controls playback. Audio and subtitle
choices are local to each viewer. The invite is valid until the host ends the room or eight hours elapse.
Rooms are stored in memory and end when the service restarts.

## Local development

Install Go 1.27 and FFmpeg. Export `TORRENTOR_ADMIN_PASSWORD` and set `TORRENTOR_SECURE_COOKIES=false`
for local HTTP. Run `go run .`. Set `TORRENTOR_DATA_DIR`, `TORRENTOR_UNPACK_DATA_DIR` or `TORRENTOR_URL`
to override local defaults. The Go binary includes the browser interface served at `/` by default.
