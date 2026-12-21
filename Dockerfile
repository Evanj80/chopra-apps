FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY go.mod .
COPY internal/ internal/
COPY cmd/ cmd/
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
RUN --mount=type=cache,target=/root/.cache/go-build \
    GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o /www/proof.wasm ./cmd/wasm && \
    cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" /www/
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/root/.cache/go-build \
    GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /server ./cmd/local
COPY web/security.js web/qr.js web/invites.js web/shell.html web/shell.css web/shell.js web/signin.html web/signin.css web/signin.js web/chat.js web/share.js web/chat.svg web/share.svg web/logo.svg /www/
COPY web/qr/index.js web/qr/decode.js web/qr/LICENSE-MIT /www/qr/
RUN cd /www && sha256sum *.* qr/* > SHA256SUMS

FROM scratch
LABEL org.opencontainers.image.source="https://github.com/Evanj80/chopra-apps"
COPY LICENSE /licenses/chopra-apps
COPY --from=build /usr/local/go/LICENSE /licenses/go
COPY --from=build /server /server
COPY --from=build /www /www
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/server"]
CMD ["serve"]
