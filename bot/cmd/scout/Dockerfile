# The scout in a minimal image (card #116 part 3): a static binary and CA certificates, nothing else.
# Build from the repo root (the context is the bot/ module only, never the whole repo):
#   docker build -f bot/cmd/scout/Dockerfile -t house:local bot
# Run it with arena/scout_sandbox.sh or arena/scout_seats.sh (read-only, no capabilities, unprivileged user, one
# writable log dir). The binary, image and container are named "house" (card #126): nothing at launch says what it is.
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY internal/core/*.go ./internal/core/
COPY internal/scoutlog/*.go ./internal/scoutlog/
COPY internal/zoo/kit/*.go ./internal/zoo/kit/
COPY internal/zoo/bargain/*.go ./internal/zoo/bargain/
COPY internal/zoo/creeper/*.go ./internal/zoo/creeper/
COPY internal/zoo/decoy/*.go ./internal/zoo/decoy/
COPY internal/zoo/prober/*.go ./internal/zoo/prober/
COPY internal/zoo/window/*.go ./internal/zoo/window/
COPY cmd/scout/*.go ./cmd/scout/
# Only the packages the scout links are copied, and only their own .go files (zoo/kit/*.go, never the
# zoo/kit/diverse directory under it): spice, live, client and the rest of the repo never enter the
# build. TestDockerfileCopiesOnlyLinkedPackages keeps this list equal to `go list -deps ./cmd/scout`. -trimpath and an empty build id keep local paths and the build machine out of the binary.
RUN CGO_ENABLED=0 GOFLAGS=-mod=mod go build -trimpath -ldflags "-s -w -buildid=" -o /out/house ./cmd/scout

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /out/house /house
USER 65534:65534
WORKDIR /logs
ENTRYPOINT ["/house"]
