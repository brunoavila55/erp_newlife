#!/usr/bin/env bash
# Gera o mapa de fundo do rastreador: recorte do Rio Grande do Sul do mapa
# mundial do Protomaps (OpenStreetMap), num arquivo .pmtiles servido pelo
# próprio app. Roda uma vez na instalação (e quando quiser atualizar as ruas);
# depois o mapa funciona sem internet.
#
# Uso: scripts/rastreador-mapa.sh [diretório]   (padrão: ./dados/rastreador)
# Zoom máximo 14 (~214 MB); o navegador amplia além disso sem perder as ruas.
set -euo pipefail

DIR="${1:-./dados/rastreador}"
BBOX="${RASTREADOR_MAPA_BBOX:--57.7,-33.8,-49.6,-27.0}" # RS inteiro
MAXZOOM="${RASTREADOR_MAPA_ZOOM:-14}"

# Build mais recente publicado pelo Protomaps (AAAAMMDD.pmtiles)
BUILD=$(curl -fsSL https://build-metadata.protomaps.dev/builds.json | grep -o '"key": *"[0-9]*\.pmtiles"' | tail -1 | grep -o '[0-9]*\.pmtiles')
[[ -n "$BUILD" ]] || { echo "não achei o build mais recente do Protomaps" >&2; exit 1; }

mkdir -p "$DIR"
DIR=$(cd "$DIR" && pwd)
echo "→ recortando $BUILD (bbox $BBOX, zoom até $MAXZOOM) em $DIR/rs.pmtiles"
docker run --rm --user "$(id -u):$(id -g)" -v "$DIR":/saida protomaps/go-pmtiles:latest \
  extract "https://build.protomaps.com/$BUILD" /saida/rs.pmtiles.novo --bbox="$BBOX" --maxzoom="$MAXZOOM"
# troca atômica: o app nunca lê um arquivo pela metade
mv "$DIR/rs.pmtiles.novo" "$DIR/rs.pmtiles"
ls -lh "$DIR/rs.pmtiles"
