# syntax=docker/dockerfile:1.7

FROM golang:1.23-bookworm AS builder
WORKDIR /src

COPY go.mod go.sum* ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg

RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags='-s -w' -o /out/its-cephfs-smartdiff ./cmd/its-cephfs-smartdiff

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/its-cephfs-smartdiff /usr/local/bin/its-cephfs-smartdiff
ENTRYPOINT ["/usr/local/bin/its-cephfs-smartdiff"]

