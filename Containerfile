FROM golang:1.27.4 AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath -buildvcs=false -ldflags='-s -w' \
    -o /out/reconciliarr ./cmd/reconciliarr

FROM scratch

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/reconciliarr /usr/local/bin/reconciliarr

USER 65532:65532
WORKDIR /config
ENTRYPOINT ["/usr/local/bin/reconciliarr"]
