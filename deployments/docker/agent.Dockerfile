# syntax=docker/dockerfile:1.7
# ObservePilot Agent image (Kubernetes DaemonSet / cluster collector, or a
# containerised host agent with the host filesystem mounted at /host).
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
      -o /out/observe-agent ./cmd/agent

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/observe-agent /usr/local/bin/observe-agent
COPY configs/agent/agent.yaml /etc/observepilot/agent.yaml
# Runs as non-root by default; Kubernetes manifests grant only the
# capabilities required by the enabled collectors.
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/observe-agent", "run", "--config", "/etc/observepilot/agent.yaml"]
