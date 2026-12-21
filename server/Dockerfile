# syntax=docker/dockerfile:1

FROM golang:1.25-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/moorctl .

FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
    && addgroup -S moorctl \
    && adduser -S -G moorctl moorctl
COPY --from=builder /out/moorctl /usr/local/bin/moorctl
USER moorctl
EXPOSE 8080
ENTRYPOINT ["moorctl"]
