#!/bin/sh
# Builds the Windows installer of MailStone Notify Verify from the Windows
# binary, on Linux:
#
#   scripts/build-msi.sh [build/bin/msn-verify-desktop-windows-amd64.exe] [out.msi]
#   → dist/mailstone-notify-verify-<version>-x64.msi, or the given path
#
# wixl (msitools) compiles build/windows/installer.wxs: the program in
# Program Files with the licence and the third-party notices, the Start menu
# shortcut, per machine. wixl knows no dialog, so the user interface
# (welcome, progress, "MailStone Notify Verify est installé", repair or
# remove, errors) is then imported by msibuild from
# build/windows/tables/*.idt, one text file per table of the Windows
# Installer database (InstallUISequence.idt replaces the sequence wixl
# wrote: its standard actions plus the dialogs). The version is the one of
# wails.json; the product code derives from it, so a rebuild of the same
# version gives the same code and a new version replaces the previous one
# (MajorUpgrade on the fixed UpgradeCode of installer.wxs). The installer
# comes out unsigned: scripts/signer-windows.sh signs the executable, builds
# the installer again from it and signs the installer.
set -eu
here=$(cd "$(dirname "$0")/.." && pwd)
pkg=mailstone-notify-verify
exe=msn-verify-desktop.exe
binary=${1:-$here/build/bin/msn-verify-desktop-windows-amd64.exe}
version=$(sed -n 's/.*"productVersion": "\(.*\)".*/\1/p' "$here/wails.json")
out=${2:-$here/dist/$pkg-$version-x64.msi}
case $out in /*) ;; *) out=$PWD/$out ;; esac

[ -n "$version" ] || { echo "productVersion absent de wails.json" >&2; exit 1; }
[ -f "$binary" ] || { echo "binaire Windows introuvable : $binary (make build-windows)" >&2; exit 1; }
command -v wixl >/dev/null || { echo "wixl absent (paquet wixl)" >&2; exit 1; }
command -v msibuild >/dev/null || { echo "msibuild absent (paquet msitools)" >&2; exit 1; }
python3 -c "import olefile" 2>/dev/null || { echo "olefile absent (paquet python3-olefile)" >&2; exit 1; }

# Product code: a UUID derived from the version (SHA-1 of the name, version
# nibble 5, RFC 4122 variant), upper case as Windows Installer expects.
h=$(printf '%s/%s' "$pkg" "$version" | sha1sum | cut -c1-32)
c=$(printf '%s' "$h" | cut -c17)
variant=$(printf '%x' $(( ($(printf '%d' "0x$c") & 3) | 8 )))
product=$(printf '%s-%s-5%s-%s%s-%s' \
    "$(printf '%s' "$h" | cut -c1-8)" "$(printf '%s' "$h" | cut -c9-12)" \
    "$(printf '%s' "$h" | cut -c14-16)" "$variant" "$(printf '%s' "$h" | cut -c18-20)" \
    "$(printf '%s' "$h" | cut -c21-32)" | tr 'a-f' 'A-F')

# wixl resolves the sources relative to its working directory and refuses
# absolute paths: the inputs are staged under their names of the installer.
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp "$binary" "$stage/$exe"
cp "$here/build/windows/icon.ico" "$stage/icon.ico"
cp "$here/build/windows/installer.wxs" "$stage/installer.wxs"
cp "$here/LICENSE" "$stage/LICENSE.txt"
cp "$here/THIRD-PARTY-NOTICES.md" "$stage/THIRD-PARTY-NOTICES.txt"
mkdir -p "$(dirname "$out")"
(cd "$stage" && wixl --arch x64 \
    -D Version="$version" -D ProductCode="$product" \
    -D Exe="$exe" -D Icon=icon.ico \
    -o "$out" installer.wxs)

# The dialogs: each .idt is imported as the table its third line names.
set --
for t in "$here"/build/windows/tables/*.idt; do
    set -- "$@" -i "$t"
done
msibuild "$out" "$@"
# msibuild may leave a table out of the order of its key, which Windows
# refuses to load (error 2229 on the Control table): every table is sorted,
# then checked.
python3 "$here/scripts/msi-sort-tables.py" "$out"
python3 "$here/scripts/msi-sort-tables.py" --verifier "$out"

echo "ProductCode $product"
msiinfo suminfo "$out"
msiinfo export "$out" Property | grep -E '^(ProductName|ProductVersion|Manufacturer|ALLUSERS|UpgradeCode)\s'
echo "--- fichiers"
# From the staging directory: msiextract also drops the Binary table streams
# (the icon of the dialogs) where it runs, even when it only lists.
(cd "$stage" && msiextract --list "$out")
echo "--- registre"
msiinfo export "$out" Registry 2>/dev/null | awk -F'\t' 'NR > 3 {print $3 "\\" $4, "[" $5 "] =", $6}'
echo "--- séquence d'installation"
msiinfo export "$out" InstallExecuteSequence | awk -F'\t' 'NR > 3 && $1 ~ /^(InstallValidate|InstallInitialize|InstallFinalize|RemoveExistingProducts)$/ {print $3, $1}' | sort -n
echo "--- interface"
msiinfo export "$out" InstallUISequence | awk -F'\t' 'NR > 3 {print $3, $1, ($2 != "" ? "[" $2 "]" : "")}' | sort -n
msiinfo export "$out" Dialog | awk -F'\t' 'NR > 3 {print $1, $4 "x" $5, "attr", $6}'
echo "$out"
