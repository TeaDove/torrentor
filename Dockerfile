FROM golang:1.27.5-trixie AS build

WORKDIR /src
ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -o /out/torrentor .

FROM debian:trixie-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl ffmpeg \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --system torrentor \
    && useradd --system --gid torrentor torrentor \
    && install -d -o torrentor -g torrentor /data/torrent /data/unpack \
    && chown torrentor:torrentor /data

COPY --from=build /out/torrentor /usr/local/bin/torrentor

ENV TORRENTOR_DATA_DIR=/data/torrent
ENV TORRENTOR_UNPACK_DATA_DIR=/data/unpack

USER torrentor
EXPOSE 8080
CMD ["/usr/local/bin/torrentor"]
