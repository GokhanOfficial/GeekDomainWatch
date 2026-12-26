FROM --platform=$BUILDPLATFORM node:24-alpine AS web-build
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.24-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY web/embed.go web/
COPY --from=web-build /web/dist web/dist/
ARG TARGETOS
ARG TARGETARCH
RUN mkdir -p /data && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w" -o /geekdomainwatch ./cmd/geekdomainwatch

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build --chown=65532:65532 /data /data
COPY --from=build /geekdomainwatch /geekdomainwatch
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s CMD ["/geekdomainwatch","healthcheck"]
ENTRYPOINT ["/geekdomainwatch"]
CMD ["serve"]
