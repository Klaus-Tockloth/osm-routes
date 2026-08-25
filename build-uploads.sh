#!/bin/sh

# ------------------------------------
# Purpose:
# - Builds uploads (tar.gz or zip) for Github project repository (assets in release section).
#
# Releases:
# - v1.0.0 - 2026-08-25: initial release
# ------------------------------------

# set -o xtrace
set -o verbose

# recreate directory
rm -r ./uploads
mkdir ./uploads

# uploads 'darwin'
tar -cvzf ./uploads/macos-amd64_osm-routes.tar.gz ./binaries/darwin-amd64/osm-routes
tar -cvzf ./uploads/macos-arm64_osm-routes.tar.gz ./binaries/darwin-arm64/osm-routes

# uploads 'linux'
tar -cvzf ./uploads/linux-amd64_osm-routes.tar.gz ./binaries/linux-amd64/osm-routes
tar -cvzf ./uploads/linux-arm64_osm-routes.tar.gz ./binaries/linux-arm64/osm-routes

# uploads 'windows'
zip ./uploads/windows-amd64_osm-routes.zip ./binaries/windows-amd64/osm-routes.exe
zip ./uploads/windows-arm64_osm-routes.zip ./binaries/windows-arm64/osm-routes.exe
