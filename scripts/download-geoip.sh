#!/usr/bin/env bash
# download-geoip.sh — download optional DB-IP Lite databases for portdx.
#
# DB-IP Lite is freely redistributable under CC BY 4.0.
# Attribution: https://db-ip.com

set -euo pipefail

MONTH=""
NO_CITY=0
if [[ "$(uname -s)" == "Darwin" ]]; then
    OUTPUT_DIR="$HOME/Library/Application Support/portdx/geoip"
else
    OUTPUT_DIR="${XDG_DATA_HOME:-$HOME/.local/share}/portdx/geoip"
fi

usage() {
    cat <<EOF
Usage: $0 [--month YYYY-MM] [--dir DIR] [--no-city]

Downloads dbip-country-lite, dbip-asn-lite, and (unless --no-city)
dbip-city-lite into DIR.

Default DIR: $OUTPUT_DIR

DB-IP Lite data is CC BY 4.0; see https://db-ip.com.
EOF
    exit 1
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --month|-m) MONTH="$2"; shift 2 ;;
        --dir|-d) OUTPUT_DIR="$2"; shift 2 ;;
        --no-city) NO_CITY=1; shift ;;
        --help|-h) usage ;;
        *) echo "Unknown argument: $1" >&2; usage ;;
    esac
done

mkdir -p "$OUTPUT_DIR"

BASE_URL="https://download.db-ip.com/free"
DBS=(dbip-country-lite dbip-asn-lite)
if [[ "$NO_CITY" -eq 0 ]]; then
    DBS+=(dbip-city-lite)
fi

download_month() {
    local m="$1"
    local db fname target url
    for db in "${DBS[@]}"; do
        fname="${db}-${m}.mmdb"
        target="${OUTPUT_DIR}/${fname}"
        if [[ -f "$target" ]]; then
            echo "  already have $fname"
            continue
        fi
        url="${BASE_URL}/${fname}.gz"
        echo "  downloading $fname"
        if ! curl -fsSL --retry 2 --connect-timeout 10 "$url" -o "${target}.gz"; then
            rm -f "${target}.gz"
            return 1
        fi
        gunzip -f "${target}.gz"
    done
}

if [[ -n "$MONTH" ]]; then
    echo "Downloading DB-IP Lite for $MONTH into $OUTPUT_DIR"
    download_month "$MONTH" || { echo "download failed" >&2; exit 1; }
else
    CURRENT=$(date +%Y-%m)
    PREVIOUS=$(date -v-1m +%Y-%m 2>/dev/null || date -d "1 month ago" +%Y-%m)
    echo "Downloading DB-IP Lite into $OUTPUT_DIR"
    if ! download_month "$CURRENT"; then
        echo "  $CURRENT unavailable, trying $PREVIOUS"
        download_month "$PREVIOUS" || { echo "download failed" >&2; exit 1; }
    fi
fi

echo "Done. Point portdx at this directory with:"
echo "  portdx --geoip-dir \"$OUTPUT_DIR\""
echo "or set geoip.dir in the portdx config file."
