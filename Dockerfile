# syntax=docker/dockerfile:1

# Build both programs into /out/usr/local/bin, as `make install` stamps each
# with the version from git describe (so .git stays in the context; see
# .dockerignore). CGO_ENABLED=0 keeps the binaries static: BLE and macOS
# serial-port detection aren't available in the image, but TCP and serial
# nodes are.
FROM golang:1.27 AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 make install DESTDIR=/out && \
    mkdir -p /out/state

# meshtastik: the one-shot CLI. Each command starts a background daemon, which
# would die with the container as soon as the command exits, so it connects
# directly unless the user overrides MESHTASTIK_NO_DAEMON.
FROM gcr.io/distroless/static-debian12:nonroot AS meshtastik
COPY --from=builder /out/usr/local/bin/meshtastik /usr/local/bin/
# distroless sets no HOME, which meshtastik needs for its device list.
ENV HOME=/home/nonroot
ENV MESHTASTIK_NO_DAEMON=1
ENTRYPOINT ["/usr/local/bin/meshtastik"]

# ircmesh: the long-running IRC server, and the default build target.
FROM gcr.io/distroless/static-debian12:nonroot AS ircmesh
COPY --from=builder /out/usr/local/bin/ircmesh /usr/local/bin/
# ircmesh saves channel memberships under $HOME/.config/ircmesh, so HOME must
# be set. The directory exists in the image and is owned by nonroot: a volume
# mounted over it is then writable, unlike one Docker creates for a missing
# path.
ENV HOME=/home/nonroot
COPY --from=builder --chown=nonroot:nonroot /out/state /home/nonroot/.config/ircmesh
VOLUME /home/nonroot/.config/ircmesh
# --listen goes in ENTRYPOINT, not CMD, on purpose: arguments from `docker run`
# are appended, and Go's flag package lets the last value win, so --listen can
# still be overridden. As CMD, `docker run img --host …` would replace it and
# the listen address would quietly fall back to loopback.
EXPOSE 6667
ENTRYPOINT ["/usr/local/bin/ircmesh", "--listen", "0.0.0.0:6667"]
