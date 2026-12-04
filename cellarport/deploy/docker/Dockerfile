# syntax=docker/dockerfile:1
#
# cellarport's container image, for Fly, Railway, Render and Cloud Run.
# cellarport builds against the decant library beside it, so the build
# context is the decant repository root:
#
#   docker build -f cellarport/deploy/docker/Dockerfile -t cellarport .

# The build stage runs natively and cross-compiles, so multi-platform builds
# don't need emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY cellarport/go.mod cellarport/go.sum ./cellarport/
RUN cd cellarport && go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN cd cellarport && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags="-s -w -X main.version=${VERSION}" -o /out/server ./cmd/server

# Distroless: no shell or package manager, runs as an unprivileged user.
# cellarport writes nothing, so it needs no volume.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/server /app/server
ENV PORT=8080
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/server"]
