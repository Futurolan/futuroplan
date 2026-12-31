#!/usr/bin/env bash
# Packs the image and the installation files into dist/futuroplan-<version>.tar.gz.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$1
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p dist "$work/futuroplan"
cp deploy/{install.sh,futuroplan.sh,.env.example,.env.online.example,LISEZMOI.md,EN-LIGNE.md} "$work/futuroplan/"
for f in compose.yaml compose.online.yaml; do
	sed "s/@VERSION@/$version/" "deploy/$f" >"$work/futuroplan/$f"
done
docker save "futuroplan:$version" | gzip >"$work/futuroplan/image.tar.gz"
# Same directory name in every version: an update is extracted over the
# previous one and keeps its .env file.
tar -C "$work" -czf "dist/futuroplan-$version.tar.gz" futuroplan
ls -lh "dist/futuroplan-$version.tar.gz"
