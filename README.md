# Torrentor

Torrentor downloads torrents and serves their files through a browser interface and an HTTP API.

## Run Torrentor

Run `docker compose up --build` from the repository root. Compose builds and starts Torrentor with FFmpeg
included. Open the published loopback address in a browser. Compose uses port 8080 by default. Set
`TORRENTOR_HTTP_PORT` to change the host port.

The `torrentor-data` volume keeps both downloaded files and unpacked media across container replacements.
Run `docker compose down` to stop the service and keep the volume.

## Local development

Install Go 1.27 and FFmpeg. Create `data/torrent` with `mkdir -p data/torrent` and run `go run .`. The app creates
its unpack directory at startup. Set `TORRENTOR_DATA_DIR`, `TORRENTOR_UNPACK_DATA_DIR`, or `TORRENTOR_URL` to
override the local defaults.

The Go binary includes the interface. It serves the web page at `/` and the API under `/api/`.
