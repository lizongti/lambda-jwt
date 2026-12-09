# Build the tiny Go TLS reverse proxy.
FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY proxy.go .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o proxy proxy.go

# Runtime: Alpine + openssl for self-signed CA/SAN certificate generation.
FROM alpine:3.20
RUN apk add --no-cache ca-certificates openssl
WORKDIR /app
COPY --from=builder /app/proxy .
COPY entrypoint.sh .
RUN chmod +x entrypoint.sh

ENV LISTEN_ADDR=0.0.0.0:443
EXPOSE 443
ENTRYPOINT ["./entrypoint.sh"]
