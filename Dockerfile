# syntax=docker/dockerfile:1
FROM golang:1.27 AS build
WORKDIR /src
# Private modules (github.com/radix54) are fetched with git, never through
# the public proxy or checksum database.
ENV GOPRIVATE=github.com/radix54/*
COPY go.mod go.sum* ./
# The token exists only while this command runs: the secret mount and the
# git URL rewrite are part of its environment, so no layer keeps them.
RUN --mount=type=secret,id=go_modules_token,env=GO_MODULES_TOKEN \
    GIT_CONFIG_COUNT=1 \
    GIT_CONFIG_KEY_0="url.https://x-access-token:${GO_MODULES_TOKEN}@github.com/radix54/.insteadOf" \
    GIT_CONFIG_VALUE_0="https://github.com/radix54/" \
    go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/anon-fb-round

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app"]
