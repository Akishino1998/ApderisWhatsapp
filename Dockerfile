FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY docs/api ./docs/api
RUN CGO_ENABLED=0 go build -trimpath -o /gateway ./cmd/gateway

FROM alpine:3.25
RUN apk upgrade --no-cache && mkdir -p /var/lib/owafs/media && chown -R 65532:65532 /var/lib/owafs
COPY --from=build /gateway /gateway
USER 65532:65532
ENTRYPOINT ["/gateway"]
