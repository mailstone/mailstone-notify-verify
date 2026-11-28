#!/usr/bin/env bash
# Image disque macOS de l'application : dist/mailstone-notify-verify-<version>-macos.dmg,
# avec l'application et un raccourci vers Applications (glisser pour
# installer). À lancer sur un Mac, après « make build-darwin ».
set -euo pipefail
cd "$(dirname "$0")/.."
product=$(sed -n 's/.*"productName": "\(.*\)".*/\1/p' wails.json)
version=$(sed -n 's/.*"productVersion": "\(.*\)".*/\1/p' wails.json)
# Wails names the bundle after "name" (mailstone-notify-verify.app); Finder
# shows the product name, given to the copy in the image.
name=$(sed -n 's/^  "name": "\(.*\)".*/\1/p' wails.json)
app="build/bin/$name.app"
[[ -d "$app" ]] || { echo "erreur : $app absent, lancer d'abord make build-darwin" >&2; exit 1; }
command -v hdiutil >/dev/null || { echo "erreur : hdiutil absent (macOS requis)" >&2; exit 1; }
stage=$(mktemp -d -t dmg)
[[ -n "$stage" && -d "$stage" ]] || { echo "erreur : dossier temporaire" >&2; exit 1; }
cleanup() { [[ -n "$stage" && "$stage" == */dmg* ]] && /bin/rm -r -f -- "$stage"; }
trap cleanup EXIT
cp -R "$app" "$stage/$product.app"
# The licence and the third-party notices travel with the application.
cp LICENSE "$stage/LICENSE.txt"
cp THIRD-PARTY-NOTICES.md "$stage/THIRD-PARTY-NOTICES.md"
# Signature ad hoc de tout le paquet (pas de compte Apple Developer) : sans
# elle, macOS sur processeur Apple déclare l'application « endommagée » au
# lieu de proposer clic droit → Ouvrir.
codesign --force --deep --sign - "$stage/$product.app"
codesign --verify --deep --strict "$stage/$product.app"
ln -s /Applications "$stage/Applications"
mkdir -p dist
out="dist/$name-$version-macos.dmg"
[[ -f "$out" ]] && /bin/rm -f -- "$out"
hdiutil create -volname "$product" -srcfolder "$stage" -ov -format UDZO "$out" >/dev/null
shasum -a 256 "$out"
