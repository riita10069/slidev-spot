# One image, one process: the binary serves the app origin (PORT) and the
# decks origin (DECKS_PORT) and keeps everything in the /data volume.
#   docker build -t slidev-spot .
#   docker run -p 3000:3000 -p 3001:3001 -v slidev-spot-data:/data \
#     -e ADMIN_USERNAME=admin -e ADMIN_PASSWORD=... slidev-spot
# ADMIN_USERNAME and ADMIN_PASSWORD are required on the first start (an empty
# /data) to create the first admin, and ignored once an admin exists.

# The UI, built into internal/web/dist (vite's outDir), which the binary embeds,
# and the CLI's npm package.
FROM node:26-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY ui/ ./
RUN npm run build
# The CLI, compiled from TypeScript and packed next to the UI; the app serves
# it as /cli/slidev-spot.tgz.
COPY cli/package.json cli/package-lock.json /src/cli/
RUN npm ci --prefix ../cli --no-audit --no-fund
COPY cli/ /src/cli/
RUN npm --prefix ../cli run build \
 && mkdir -p ../internal/web/dist/cli \
 && npm pack ../cli --pack-destination ../internal/web/dist/cli --silent >/dev/null \
 && mv ../internal/web/dist/cli/slidev-spot-*.tgz ../internal/web/dist/cli/slidev-spot.tgz

# The CLI, packed into the tarball that the binary serves at
# /cli/slidev-spot.tgz (npx runs it on the publisher's machine, not here).
FROM node:26-alpine AS cli
WORKDIR /src/cli
COPY cli/package.json cli/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY cli/ ./
RUN mkdir /out \
 && npm run build \
 && tgz=$(npm pack --silent --pack-destination /out) \
 && mv "/out/$tgz" /out/slidev-spot.tgz

# The binary, built the same way as `make build`.
FROM golang:1.26-alpine AS server
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=ui /src/internal/web/dist/ internal/web/dist/
COPY --from=cli /out/slidev-spot.tgz internal/web/cli/slidev-spot.tgz
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /out/slidev-spot ./cmd/slidev-spot \
 && mkdir /out/data

# No shell and no Node at runtime. nonroot is uid 65532, which owns /data so
# a fresh named volume mounted there is writable.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=server /out/slidev-spot /slidev-spot
COPY --from=server --chown=65532:65532 /out/data /data
ENV PORT=3000 DECKS_PORT=3001 DATA_DIR=/data
VOLUME /data
EXPOSE 3000 3001
ENTRYPOINT ["/slidev-spot"]
