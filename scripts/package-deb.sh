#!/bin/sh
set -eu

if [ "$#" -ne 4 ]; then
	echo "Usage: $0 BINARY VERSION ARCHITECTURE OUTPUT_DIR" >&2
	exit 2
fi

binary=$1
version=$2
architecture=$3
output_dir=$4

if [ ! -f "$binary" ]; then
	echo "Binary not found: $binary" >&2
	exit 1
fi
case "$version" in
	[0-9]*)
		case "$version" in
			*[!0-9A-Za-z.+:~-]*)
				echo "Invalid Debian package version: $version" >&2
				exit 1
				;;
		esac
		;;
	*)
		echo "Version must start with a digit: $version" >&2
		exit 1
		;;
esac
case "$architecture" in
	amd64|arm64|armhf) ;;
	*)
		echo "Unsupported Debian architecture: $architecture" >&2
		exit 1
		;;
esac

if ! command -v dpkg-deb >/dev/null 2>&1; then
	echo "dpkg-deb is required to build Debian packages" >&2
	exit 1
fi

package_root=$(mktemp -d)
trap 'rm -rf "$package_root"' EXIT
trap 'exit 1' HUP INT TERM

mkdir -p "$package_root/DEBIAN" "$package_root/usr/bin" "$output_dir"
chmod 0755 "$package_root"
install -m 0755 "$binary" "$package_root/usr/bin/yarr"
cat > "$package_root/DEBIAN/control" <<EOF
Package: yarr
Version: $version
Section: net
Priority: optional
Architecture: $architecture
Depends: libc6, librtlsdr0, libzmq5
Maintainer: mddspb
Description: RTL-SDR I/Q stream router using ZeroMQ
 YARR publishes fixed-size I/Q packets and supports remote receiver control.
EOF

dpkg-deb --build --root-owner-group "$package_root" "$output_dir/yarr_${version}_${architecture}.deb"
