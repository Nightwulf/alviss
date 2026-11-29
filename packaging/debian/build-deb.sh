#!/bin/sh
# Builds a .deb of Alviss for Ubuntu 26.04 on amd64. Run it in an Ubuntu
# 26.04 system with Go 1.27, git, a C++ compiler, pkg-config, qt6-base-dev and
# dpkg-dev installed. The package is written to the parent directory of the
# repository. MAINTAINER sets the Maintainer field.
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# The version is the output of git describe --tags (PLAT-015), or of git
# describe --tags --all where no tag is reachable.
version=$(cd "$root" && (git describe --tags 2>/dev/null || git describe --tags --all))
# Debian versions consist of digits, letters and . + ~ and start with a digit:
# v1.0.0-3-gabc123 becomes 1.0.0+3.gabc123.
debversion=$(printf '%s' "$version" | sed -e 's/^v//' -e 's/-\([0-9][0-9]*\)-g/+\1.g/' -e 's/[^A-Za-z0-9.+~]/./g')
case "$debversion" in
[0-9]*) ;;
*) debversion="0~$debversion" ;;
esac

stage="$work/stage"
(cd "$root" && go build -trimpath -ldflags "-X main.version=$version" -o "$work/alviss" .)
install -Dm755 "$work/alviss" "$stage/usr/bin/alviss"
install -Dm644 "$root/packaging/alviss.desktop" "$stage/usr/share/applications/alviss.desktop"
install -Dm644 "$root/media/alviss.png" "$stage/usr/share/icons/hicolor/512x512/apps/alviss.png"

# dpkg-shlibdeps derives the runtime dependencies, such as the Qt 6 packages,
# from the libraries the binary links against.
mkdir -p "$work/shlibs/debian"
printf 'Source: alviss\n\nPackage: alviss\nArchitecture: amd64\n' > "$work/shlibs/debian/control"
depends=$(cd "$work/shlibs" && dpkg-shlibdeps -O -e "$stage/usr/bin/alviss" | sed -n 's/^shlibs:Depends=//p')

mkdir -p "$stage/DEBIAN"
cat > "$stage/DEBIAN/control" <<CONTROL
Package: alviss
Version: $debversion
Section: devel
Priority: optional
Architecture: amd64
Maintainer: ${MAINTAINER:-nightwulf}
Installed-Size: $(du -sk "$stage/usr" | cut -f1)
Depends: $depends
Homepage: https://github.com/nightwulf/alviss
Description: Native desktop client for REST and RESTful APIs
 Alviss sends HTTP requests organized in workspaces, with environments,
 templates, secrets and authentication, and shows the responses.
CONTROL

output="$(dirname "$root")/alviss_${debversion}_amd64.deb"
dpkg-deb --build --root-owner-group "$stage" "$output"
echo "$output"
