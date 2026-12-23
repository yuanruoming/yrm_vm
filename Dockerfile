# Stage 1: the page
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Stage 2: the server, with the page inside
FROM golang:1-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY web/embed.go ./web/embed.go
COPY --from=web /src/web/dist ./web/dist
ARG VERSION=dev
ARG COMMIT=
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags="-s -w -X yrm_vm/internal/version.Version=${VERSION} -X yrm_vm/internal/version.Commit=${COMMIT}" \
    -o /out/yrm_vm ./cmd/server

# Stage 3: runtime
FROM alpine:3
RUN apk upgrade --no-cache && apk add --no-cache tzdata
WORKDIR /app
COPY --from=server /out/yrm_vm /app/yrm_vm
ENV LISTEN_ADDR=":10445" DATA_DIR="/app/data"
EXPOSE 10445
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 CMD ["/app/yrm_vm", "healthcheck"]
ENTRYPOINT ["/app/yrm_vm"]
