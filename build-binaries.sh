#!/bin/sh

# ------------------------------------
# Purpose:
# - Build binary for all target system (from macOS).
#
# Releases:
# - v1.0.0 - 2026-08-25: first release
# - v1.1.0 - 2026-09-04: test run added
# ------------------------------------

# set -o xtrace
set -o errexit
set -o verbose

# renew vendor content
go mod tidy
go mod vendor

# lint
golangci-lint run --no-config --enable gocritic
revive

# security
govulncheck ./...
gosec -exclude=G304 ./...

# show compiler version
go version

# compile 'darwin'
go build -v

# test application
# go test -v ./...

# compile 'darwin' (macOS)
env GOOS=darwin GOARCH=arm64 go build -v -o binaries/darwin-arm64/osm-routes
env GOOS=darwin GOARCH=amd64 go build -v -o binaries/darwin-amd64/osm-routes

# compile 'linux'
env GOOS=linux GOARCH=amd64 go build -v -o binaries/linux-amd64/osm-routes
env GOOS=linux GOARCH=arm64 go build -v -o binaries/linux-arm64/osm-routes

# compile 'windows'
env GOOS=windows GOARCH=amd64 go build -v -o binaries/windows-amd64/osm-routes.exe
env GOOS=windows GOARCH=arm64 go build -v -o binaries/windows-arm64/osm-routes.exe

