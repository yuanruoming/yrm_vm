# Stage 1: the script of the page, with noVNC inside
FROM node:22-alpine AS web
WORKDIR /src
COPY package.json package-lock.json app.src.js ./
RUN npm ci && npm run build

# Stage 2: the server
FROM golang:1-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY web/ ./web/
COPY --from=web /src/web/app.js ./web/app.js
RUN go vet . && go test . && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/yrm_vm_probe .

# Stage 3: runtime
FROM alpine:3
RUN apk upgrade --no-cache && apk add --no-cache tzdata
COPY --from=server /out/yrm_vm_probe /app/yrm_vm_probe
EXPOSE 10445
ENTRYPOINT ["/app/yrm_vm_probe"]
