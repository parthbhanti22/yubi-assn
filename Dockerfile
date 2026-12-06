# syntax=docker/dockerfile:1
# Go version is pinned by exact tag. Standard library only: there are no third-party
# modules, so there is nothing else to pin (go.mod has no `require` lines).
# TODO (morning): after `docker pull golang:1.22.10-bookworm`, pin the digest:
#   FROM golang:1.22.10-bookworm@sha256:<digest> AS build
ARG GO_VERSION=1.22.10
FROM golang:${GO_VERSION}-bookworm AS build
WORKDIR /src
COPY go.mod ./
COPY src ./src
COPY tests ./tests
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
RUN go build -ldflags="-s -w" -o /out/bondpricer ./src/cmd/bondpricer

# `docker build --target test .` runs the full suite inside the container.
FROM build AS test
RUN go vet ./... && go test ./... -count=1

# Final image: a single static binary plus the sample data.
FROM scratch AS runtime
COPY --from=build /out/bondpricer /bondpricer
COPY examples /examples
ENTRYPOINT ["/bondpricer"]
CMD ["demo", "-examples", "/examples/sample_requests.json", "-out", "/out"]
