#!/bin/sh
# Builds the Debian package of MailStone Notify Verify from the Linux binaries:
#
#   scripts/build-deb.sh [build/bin/msn-verify-desktop-linux-amd64] [dist/msn-verify-linux-amd64]
#   → dist/mailstone-notify-verify_<version>_amd64.deb
#
# The package installs the desktop application as /usr/bin/msn-verify-desktop,
# its entry in the application menu and in "Open with" of zip archives, the
# icons of the hicolor theme, the command msn-verify (when its binary is
# given or present in dist/), the licence, the notices of the third-party
# components and the changelog. Nothing runs at installation: the desktop
# caches are refreshed by the dpkg triggers of desktop-file-utils and
# hicolor-icon-theme.
#
# Needs dpkg-deb 1.19 or later (--root-owner-group) and objdump (binutils),
# which reads the glibc floor off the binary. The version is the one of
# wails.json.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
pkg=mailstone-notify-verify
arch=amd64
desktop=${1:-$here/build/bin/msn-verify-desktop-linux-$arch}
cli=${2:-$here/dist/msn-verify-linux-$arch}
version=$(sed -n 's/.*"productVersion": "\(.*\)".*/\1/p' "$here/wails.json")
out=$here/dist/${pkg}_${version}_${arch}.deb

[ -n "$version" ] || { echo "productVersion absent de wails.json" >&2; exit 1; }
[ -x "$desktop" ] || { echo "binaire Linux introuvable : $desktop (make build-linux)" >&2; exit 1; }
command -v dpkg-deb >/dev/null || { echo "dpkg-deb absent" >&2; exit 1; }
command -v objdump >/dev/null || { echo "objdump absent (paquet binutils)" >&2; exit 1; }

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT

install -D -m 0755 "$desktop" "$stage/usr/bin/msn-verify-desktop"
if [ -x "$cli" ]; then
    install -D -m 0755 "$cli" "$stage/usr/bin/msn-verify"
else
    echo "commande msn-verify absente ($cli, make cli) : paquet sans la commande" >&2
fi
install -D -m 0644 "$here/build/linux/$pkg.desktop" "$stage/usr/share/applications/$pkg.desktop"
for s in 16 24 32 48 64 128 256 512; do
    install -D -m 0644 "$here/build/linux/icons/hicolor/${s}x${s}/apps/$pkg.png" \
        "$stage/usr/share/icons/hicolor/${s}x${s}/apps/$pkg.png"
done
install -D -m 0644 "$here/LICENSE" "$stage/usr/share/doc/$pkg/copyright"
install -D -m 0644 "$here/THIRD-PARTY-NOTICES.md" "$stage/usr/share/doc/$pkg/THIRD-PARTY-NOTICES.md"
gzip -9n -c "$here/CHANGELOG.md" > "$stage/usr/share/doc/$pkg/changelog.gz"
chmod 0644 "$stage/usr/share/doc/$pkg/changelog.gz"
find "$stage" -type d -exec chmod 0755 {} +

# The glibc floor is the highest symbol version the binary links (built on
# Ubuntu 22.04: 2.34 or 2.35); GTK 3 and WebKitGTK 4.1 are the libraries the
# application loads. Ubuntu 24.04 names the GTK package libgtk-3-0t64.
glibc=$(objdump -T "$stage/usr/bin/msn-verify-desktop" | grep -o 'GLIBC_[0-9.]*' | sed 's/GLIBC_//' | sort -t. -k1,1n -k2,2n | tail -1)
[ -n "$glibc" ] || glibc=2.34

size=$(du -sk "$stage" | cut -f1)
mkdir -p "$stage/DEBIAN"
(cd "$stage" && find usr -type f | LC_ALL=C sort | xargs md5sum > DEBIAN/md5sums)
cat > "$stage/DEBIAN/control" <<CONTROL
Package: $pkg
Version: $version
Section: utils
Priority: optional
Architecture: $arch
Installed-Size: $size
Maintainer: MailStone <contact@mailstone.fr>
Homepage: https://github.com/mailstone/mailstone-notify-verify
Depends: libc6 (>= $glibc), libgtk-3-0t64 (>= 3.24) | libgtk-3-0 (>= 3.24), libwebkit2gtk-4.1-0 (>= 2.36)
Description: vérification des dossiers de preuve MailStone Notify
 MailStone Notify Verify refait, hors ligne, toute la preuve d'une campagne
 MailStone Notify à partir du dossier de preuve remis au destinataire :
 messages tels que remis au relais, faits d'émission et d'acheminement,
 arbres de Merkle, jetons d'horodatage RFC 3161, ancrages Stellar sur
 demande. Il écrit le procès-verbal d'une campagne ou le document de preuve
 d'une ligne, et ne partage aucun code avec le service qui a envoyé.
 .
 Le paquet installe l'application de bureau (menu des applications, « Ouvrir
 avec » des archives zip) et la commande msn-verify pour l'audit scripté.
CONTROL

mkdir -p "$(dirname "$out")"
# xz rather than the zstd that dpkg-deb picks by default on Ubuntu: Debian 11
# and older tools do not read zstd archives.
dpkg-deb --build --root-owner-group -Zxz "$stage" "$out" >/dev/null
dpkg-deb --info "$out"
dpkg-deb --contents "$out" | awk '{print $1, $2, $NF}'
echo "$out"
