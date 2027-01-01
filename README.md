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

Forward WebSocket upgrades for `/rooms/<room>/sync` and authenticated Watch routes ending in
`/playback/segments`. Watch can fetch up to four HLS video segments in parallel over these connections.
If a connection fails, playback falls back to HTTP. Downloads always serve the original files.
With nginx, use HTTP/1.1 upstream and forward the `Upgrade` and `Connection` headers as described in the
[nginx WebSocket documentation](https://nginx.org/en/docs/http/websocket.html).

Set `TORRENTOR_HLS_MBPS` to share an outbound bandwidth limit in megabits per second across all HLS viewers.
The default value of zero disables the limit. The limit covers video and audio segments over HTTP and
WebSocket. It does not apply to original file downloads or direct playback.

## Watch Together

Open a video and choose **Watch together**. Signed-in viewers can join from **Rooms** next to **Watch history**.
Each active room shows the creator, a six-character ID, the current video and the number of viewers.
Use **Copy invite** to share a link that also works when the room is empty.
Each viewer must sign in. The invite works for up to eight hours. Everyone in the room can play,
pause, seek or copy the invitation. **Leave room** returns to individual playback. **End for everyone**
asks for confirmation before disconnecting all viewers. Progress is saved in each viewer's watch history.
Quality, sound and subtitles are personal. Rooms end on service restart or when the creator signs out.

Use **Previous** and **Next** to browse videos in the same torrent in lexicographic path order.
In a room, these controls switch the video for everyone and pause it at the start. The invitation stays valid.
If the browser blocks automatic playback, select **Play in sync** to join at the current room position.
Press **Space** or **K** to play or pause, **J** or **L** to seek five seconds back or forward, and **F** to
toggle fullscreen. The player controls stay available in fullscreen.

Use **In progress** in **Watch history** to find unfinished videos. **View episodes** opens the file list
when the torrent has multiple playable videos.

## Local development

Install Go 1.27 and FFmpeg. Export `TORRENTOR_ADMIN_PASSWORD` and set `TORRENTOR_SECURE_COOKIES=false`
for local HTTP. Run `go run .`. Set `TORRENTOR_DATA_DIR`, `TORRENTOR_UNPACK_DATA_DIR` or `TORRENTOR_URL`
to override local defaults. The Go binary includes the browser interface served at `/` by default.
