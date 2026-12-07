# syntax=docker/dockerfile:1.7
# ObservePilot Platform API image.
# Compile on the build host and cross-compile for the target platform
# (fast multi-arch builds without QEMU-emulated Go compilation).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=dev COMMIT=none DATE=unknown
ARG TARGETOS=linux TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w \
      -X github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo.Version=${VERSION} \
      -X github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo.Commit=${COMMIT} \
      -X github.com/digitalrealmforgestudios/observepilot/internal/shared/buildinfo.Date=${DATE}" \
      -o /out/observepilot-api ./cmd/api
# Writable state directory (web terminal recordings) owned by the runtime user.
RUN mkdir -p /out/state/terminal-recordings

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/observepilot-api /usr/local/bin/observepilot-api
COPY configs/platform/platform.yaml /etc/observepilot/platform.yaml
COPY packaging/linux/install-agent.sh /usr/share/observepilot/install-agent.sh
COPY --from=build --chown=nonroot:nonroot /out/state /var/lib/observepilot
USER nonroot:nonroot
EXPOSE 8080 4319 9090
ENTRYPOINT ["/usr/local/bin/observepilot-api", "--config", "/etc/observepilot/platform.yaml"]
