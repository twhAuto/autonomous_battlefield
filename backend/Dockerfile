# Builds the API, engine, AI gateway, and agent binaries and packages them with their runtime
# configuration in a non-root image. Game content and migrations are embedded in the binaries.

# Base image: golang:1.26.11-alpine
FROM golang@sha256:ae52b5bc6ed045a9ed26ab03dc19327a802a9cc9aa8b27ed57f5c6b60579b0bb AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build \
      -trimpath \
      -ldflags="-s -w" \
      -o /out/server \
      ./cmd/server \
    && CGO_ENABLED=0 go build \
      -trimpath \
      -ldflags="-s -w" \
      -o /out/engine \
      ./cmd/engine \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/agent ./cmd/agent \
    && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ai-gateway ./cmd/aigateway

# Base image: alpine:3.23
FROM alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2 AS runtime

RUN apk upgrade --no-cache \
    && apk add --no-cache ca-certificates \
    && addgroup -S -g 10001 battlefield \
    && adduser -S -D -H -u 10001 -G battlefield battlefield

WORKDIR /app

COPY --from=build --chown=battlefield:battlefield /out/server /app/server
COPY --from=build --chown=battlefield:battlefield /out/engine /app/engine
COPY --from=build --chown=battlefield:battlefield /out/agent /app/agent
COPY --from=build --chown=battlefield:battlefield /out/ai-gateway /app/ai-gateway
# Pre-rename path for the same binary; the gateway Deployment still runs it so that
# image-only rollbacks to older images keep working. Remove with that command.
COPY --from=build --chown=battlefield:battlefield /out/ai-gateway /app/mcp
COPY --chown=battlefield:battlefield config.yaml /app/config.yaml

USER battlefield

EXPOSE 8080 8081 8083 8084

ENTRYPOINT ["/app/server"]
CMD ["-config", "/app/config.yaml"]
