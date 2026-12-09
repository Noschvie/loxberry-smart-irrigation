# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
#
# Device simulator for the API conformance tests. Build context is the
# repository root (one Go module, E-01).

FROM --platform=$BUILDPLATFORM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY test/devicesim/ ./test/devicesim/
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /out/devicesim ./test/devicesim

FROM debian:trixie-slim
COPY --from=build /out/devicesim /usr/local/bin/devicesim
# Port 443 below 1024: the simulator runs as root inside the test network.
EXPOSE 8080 8081 443
HEALTHCHECK --interval=2s --timeout=3s --retries=30 CMD ["/usr/local/bin/devicesim", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/devicesim"]
