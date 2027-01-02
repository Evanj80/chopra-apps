# Build only the isolated Plex Cleanup application.
FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
RUN apk add --no-cache nodejs npm build-base sqlite-dev ca-certificates
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci --ignore-scripts
COPY go.mod *.go ./
COPY internal/ ./internal/
COPY src/ ./src/
COPY index.html tsconfig.json vite.config.ts ./
RUN npm run build
ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=1 GOTOOLCHAIN=local
RUN mkdir -p /out && test "$TARGETOS" = "$(go env GOOS)" && test "$TARGETARCH" = "$(go env GOARCH)" && \
    go build -trimpath -ldflags="-s -w" -o /out/plex-cleanup .
RUN cp -L /usr/lib/libsqlite3.so.0 /out/libsqlite3.so.0 && mkdir -p /out/data && chown 65532:65532 /out/data

FROM scratch
COPY --from=build /lib/ /lib/
COPY --from=build /out/libsqlite3.so.0 /usr/lib/libsqlite3.so.0
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build --chown=65532:65532 /out/data /data
COPY --from=build /out/plex-cleanup /plex-cleanup
USER 65532:65532
ENV PURGE_ADDR=0.0.0.0:8788 PURGE_MODE=plex
EXPOSE 8788
ENTRYPOINT ["/plex-cleanup"]
