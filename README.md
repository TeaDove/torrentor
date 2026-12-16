# Torrentor

Torrentor downloads torrents and serves their files through an HTTP API.

## Run the backend

Run `docker compose up --build` from the repository root. Compose builds and
starts the backend with FFmpeg included. The API listens on loopback at port
8080 by default. Set `TORRENTOR_HTTP_PORT` to change the host port.

The `torrentor-data` volume keeps both downloaded files and unpacked media
across container replacements. Run `docker compose down` to stop the service
and keep the volume.

## Local development

Install Go 1.27 and FFmpeg. Create `data/torrent` with `mkdir -p data/torrent`
and run `go run .`. The backend creates its unpack directory at startup.
Set `TORRENTOR_DATA_DIR`, `TORRENTOR_UNPACK_DATA_DIR`, or `TORRENTOR_URL` to
override the local defaults.

See [frontend setup](frontend/README.md) to start the frontend separately.
