# One image: the Go service plus the built web page it serves at /.
# Build stages run on the build machine's platform and cross-compile, so an
# Apple-silicon laptop builds the linux/amd64 image quickly.

FROM --platform=$BUILDPLATFORM node:26-alpine AS web
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27 AS server
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
COPY db/go.mod db/go.sum ./db/
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/server /app/server
COPY --from=web /web/dist /app/web
# The product overview, served at /overview.html next to the page.
COPY docs/MES-overview.html /app/web/overview.html
ENV MES_WEB_DIR=/app/web
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/app/server"]
