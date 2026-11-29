# syntax=docker/dockerfile:1
FROM golang:latest AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 make install DESTDIR=/out

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/ /

ENTRYPOINT ["/usr/local/bin/meshtastik"]
