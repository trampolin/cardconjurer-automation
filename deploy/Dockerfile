# syntax=docker/dockerfile:1

# Stage 1: build the Angular web UI (Angular 20 needs Node ^20.19 or ^22.12).
FROM node:22.14-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

# Stage 2: build the Go binary (assets are go:embed-ed).
FROM golang:1.24.3-alpine AS gobuild
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/cardconjurer-automation . \
    && mkdir -p /out/cache

# Stage 3: minimal runtime with CA certificates, non-root by default.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=gobuild /out/cardconjurer-automation /app/cardconjurer-automation
COPY --from=frontend /src/frontend/dist/frontend/browser /app/frontend
# Mount point of the Scryfall cache volume. A fresh named volume copies owner
# and mode from this directory, so it is world-writable (sticky) to work for the
# arbitrary host UID that compose sets with `user:`.
COPY --from=gobuild --chmod=1777 /out/cache /cache
EXPOSE 8080
ENTRYPOINT ["/app/cardconjurer-automation"]
# compose.yaml overrides this CMD (it adds --projects-dir); keep both in sync.
CMD ["serve", "--addr", "0.0.0.0:8080", "--frontend-dir", "/app/frontend", "--scryfall-cache", "/cache"]
