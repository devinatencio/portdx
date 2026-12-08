#!/usr/bin/env bash
set -euo pipefail

ROOT=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

VERSION=${VERSION:-0.9.28}
RELEASE=${RELEASE:-1}
MAINTAINER=${MAINTAINER:-Devin Atencio <devinatencio@users.noreply.github.com>}
HOMEPAGE=${HOMEPAGE:-https://github.com/devinatencio/portdx}
ARCHES=${ARCHES:-"amd64 arm64"}
DIST="$ROOT/dist"

mkdir -p "$DIST"
rm -rf "$DIST"/portdx_*_linux_*
rm -f "$DIST"/portdx_*.deb "$DIST"/portdx-*.rpm "$DIST/checksums.txt" "$DIST/portdx.1.gz"

gzip -9n -c docs/portdx.1 > "$DIST/portdx.1.gz"

for arch in $ARCHES; do
  case "$arch" in
    amd64) rpmarch=x86_64 ;;
    arm64) rpmarch=aarch64 ;;
    *) rpmarch=$arch ;;
  esac

  echo "==> linux/$arch"
  outdir="$DIST/portdx_${VERSION}_linux_${arch}"
  rm -rf "$outdir"
  mkdir -p "$outdir"

  CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o "$outdir/portdx" ./cmd/portdx
  cp README.md LICENSE docs/portdx.1 "$outdir/"
  install -m 0755 scripts/download-geoip.sh "$outdir/portdx-download-geoip"
  install -m 0644 completions/portdx.toml "$outdir/portdx-lig.toml"

  tar -C "$DIST" -czf "$DIST/portdx_${VERSION}_linux_${arch}.tar.gz" "portdx_${VERSION}_linux_${arch}"

  # Debian package
  pkg="$DIST/deb-${arch}"
  rm -rf "$pkg"
  mkdir -p "$pkg/DEBIAN" "$pkg/usr/bin" "$pkg/usr/share/doc/portdx" "$pkg/usr/share/man/man1" "$pkg/usr/share/portdx/lig"
  install -m 0755 "$outdir/portdx" "$pkg/usr/bin/portdx"
  install -m 0755 "$outdir/portdx-download-geoip" "$pkg/usr/bin/portdx-download-geoip"
  install -m 0644 completions/portdx.toml "$pkg/usr/share/portdx/lig/portdx.toml"
  install -m 0644 README.md LICENSE "$pkg/usr/share/doc/portdx/"
  install -m 0644 "$DIST/portdx.1.gz" "$pkg/usr/share/man/man1/portdx.1.gz"

  size=$(du -sk "$pkg/usr" | awk '{print $1}')
  cat > "$pkg/DEBIAN/control" <<EOF
Package: portdx
Version: $VERSION
Architecture: $arch
Maintainer: $MAINTAINER
Section: utils
Priority: optional
Installed-Size: $size
Homepage: $HOMEPAGE
Description: port and connection diagnostics
 portdx finds the process behind a TCP/UDP port, shows its connections
 and outbound peers, and can terminate listeners safely. It includes a
 terminal UI with service, app, outbound, and endpoint-summary views.
EOF

  (
    cd "$pkg"
    : > DEBIAN/md5sums
    find usr -type f | sort | while IFS= read -r f; do
      if command -v md5sum >/dev/null 2>&1; then
        hash=$(md5sum "$f" | awk '{print $1}')
      else
        hash=$(md5 -q "$f")
      fi
      printf '%s  %s\n' "$hash" "$f" >> DEBIAN/md5sums
    done
  )

  dpkg-deb --build --root-owner-group -Zxz "$pkg" "$DIST/portdx_${VERSION}_${arch}.deb" >/dev/null
  rm -rf "$pkg"

  # RPM package (AlmaLinux/RHEL/Fedora), built with nfpm when available.
  if command -v nfpm >/dev/null 2>&1; then
    cfg="$DIST/nfpm-${arch}.yaml"
    cat > "$cfg" <<EOF
name: portdx
arch: "$arch"
platform: linux
version: "$VERSION"
release: "$RELEASE"
section: utils
priority: optional
maintainer: "$MAINTAINER"
vendor: "Devin Atencio"
homepage: "$HOMEPAGE"
license: "MIT"
description: |
  portdx finds the process behind a TCP/UDP port, shows its connections
  and outbound peers, and can terminate listeners safely. It includes a
  terminal UI with service, app, outbound, and endpoint-summary views.
contents:
  - src: "$outdir/portdx"
    dst: /usr/bin/portdx
    file_info:
      mode: 0755
  - src: "$outdir/portdx-download-geoip"
    dst: /usr/bin/portdx-download-geoip
    file_info:
      mode: 0755
  - src: "$ROOT/completions/portdx.toml"
    dst: /usr/share/portdx/lig/portdx.toml
    file_info:
      mode: 0644
  - src: "$ROOT/README.md"
    dst: /usr/share/doc/portdx/README.md
  - src: "$ROOT/LICENSE"
    dst: /usr/share/licenses/portdx/LICENSE
  - src: "$DIST/portdx.1.gz"
    dst: /usr/share/man/man1/portdx.1.gz
    file_info:
      mode: 0644
rpm:
  summary: "Port and connection diagnostics"
  group: "Applications/System"
  compression: xz
EOF
    nfpm package -f "$cfg" -p rpm -t "$DIST/portdx-${VERSION}-${RELEASE}.${rpmarch}.rpm"
    rm -f "$cfg"
  else
    echo "    nfpm not found; skipping RPM for $arch" >&2
  fi

  rm -rf "$outdir"
  echo "    $DIST/portdx_${VERSION}_linux_${arch}.tar.gz"
  echo "    $DIST/portdx_${VERSION}_${arch}.deb"
  if [ -f "$DIST/portdx-${VERSION}-${RELEASE}.${rpmarch}.rpm" ]; then
    echo "    $DIST/portdx-${VERSION}-${RELEASE}.${rpmarch}.rpm"
  fi
done

if command -v shasum >/dev/null 2>&1; then
  ( cd "$DIST" && shasum -a 256 portdx_"$VERSION"_*.tar.gz portdx_"$VERSION"_*.deb portdx-"$VERSION"-*.rpm portdx.1.gz > checksums.txt )
else
  ( cd "$DIST" && sha256sum portdx_"$VERSION"_*.tar.gz portdx_"$VERSION"_*.deb portdx-"$VERSION"-*.rpm portdx.1.gz > checksums.txt )
fi

echo
echo "==> checksums"
cat "$DIST/checksums.txt"
