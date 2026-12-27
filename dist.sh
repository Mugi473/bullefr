#!/bin/bash
# Compresse l'interface et les modèles, embarqués ensuite dans le programme
set -e; cd "$(dirname "$0")"; rm -rf dist; mkdir -p dist
(cd web && find . -type f ! -name '*.ttf') | while read f; do mkdir -p "dist/$(dirname "$f")"; gzip -9 -n -c "web/$f" > "dist/$f.gz"; done
