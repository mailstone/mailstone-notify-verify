#!/usr/bin/env bash
# mentions-tiers.sh — (re)génère THIRD-PARTY-NOTICES.md : les composants de
# tiers livrés avec MailStone Notify Verify (modules Go compilés dans les cinq
# exécutables de la commande msn-verify et dans l'application de bureau
# msn-verify-desktop pour Linux, Windows et macOS, bibliothèque standard de
# Go), leur licence, leurs sources et le texte de chaque licence (même outil
# que MailStone Signer et Trace Sync).
#
#   scripts/mentions-tiers.sh             régénère THIRD-PARTY-NOTICES.md
#   scripts/mentions-tiers.sh --verifier  vérifie que le fichier est à jour (code 1 sinon)
#
# La liste des modules est celle des paquets réellement compilés pour chaque
# plateforme livrée (`go list -deps ./cmd/msn-verify`, cgo inactif comme dans
# la chaîne de livraison ; `go list -deps .` pour l'application de bureau, cgo
# actif et étiquette webkit2_41 sous Linux) : un module présent dans go.mod
# mais jamais compilé n'est pas distribué. Les composants du système que
# l'application appelle sans les distribuer (WebKitGTK, WebView2, WebKit) sont
# nommés dans le texte, pas dans la table. Échoue si un module n'a pas de fichier de licence
# reconnu, ou s'il est sous une licence copyleft forte (GPL, LGPL, AGPL) : c'est
# le contrôle de la mesure A.5.32 (INV-LIC-001 §5.2) pour cet outil.
#
# Prérequis : Go et l'accès au proxy Go (téléchargement des sources des modules).
set -euo pipefail
export LC_COLLATE=C LC_ALL=C   # ordre stable d'un poste à l'autre
cd "$(dirname "$0")/.."
SORTIE=THIRD-PARTY-NOTICES.md
VERIFIER=0
[ "${1:-}" = "--verifier" ] && VERIFIER=1

T=$(mktemp -d); trap 'rm -rf "$T"' EXIT

echo "== Modules compilés (Linux, macOS, Windows)" >&2
FMT='{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{if .Replace}}local{{else}}proxy{{end}}{{end}}{{end}}'
{
  # La commande : mêmes cibles et cgo inactif que la chaîne de livraison.
  for cible in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
    CGO_ENABLED=0 GOOS=${cible%/*} GOARCH=${cible#*/} GOFLAGS="-mod=mod -buildvcs=false" go list -deps \
      -f "$FMT" ./cmd/msn-verify | sort -u | sed "s|\$| $cible|"
  done
  # L'application de bureau (paquet racine) : WebKitGTK 4.1 sous Linux (cgo), WebView2 sous Windows, WebKit sous macOS.
  for cible in linux/amd64 windows/amd64 darwin/amd64 darwin/arm64; do
    tags=""; [ "$cible" = linux/amd64 ] && tags="-tags webkit2_41"
    CGO_ENABLED=1 GOOS=${cible%/*} GOARCH=${cible#*/} GOFLAGS="-mod=mod -buildvcs=false" go list -deps $tags \
      -f "$FMT" . | sort -u | sed "s|\$| $cible|"
  done
} | sort | awk '{ k=$1" "$2" "$3; if (k in p) p[k]=p[k]", "$4; else p[k]=$4 } END { for (k in p) print k, p[k] }' \
  | sort > "$T/mods"

licence_de() {   # $1 = fichier → identifiant SPDX, ou "?"
  local f=$1
  if   grep -qi "Mozilla Public License" "$f"; then echo MPL-2.0
  elif grep -qiE "GNU (AFFERO|LESSER|LIBRARY)? ?GENERAL PUBLIC LICENSE" "$f"; then echo GPL
  elif grep -qi "Apache License" "$f"; then echo Apache-2.0
  elif grep -qi "Permission is hereby granted, free of charge" "$f"; then echo MIT
  elif grep -qi "Neither the name" "$f" || grep -qiE "names of (its|the) contributors may be used" "$f"; then echo BSD-3-Clause
  elif grep -qi "Redistribution and use in source and binary forms" "$f"; then echo BSD-2-Clause
  elif grep -qiE "Permission to use, copy, modify, and(/or)? distribute" "$f"; then echo ISC
  elif grep -qiE "dedicated to the public domain|Is Public Domain" "$f"; then echo Public-Domain
  else echo "?"; fi
}
echappe() { echo "$1" | sed 's/[A-Z]/!&/g' | tr 'A-Z' 'a-z'; }   # chemins du proxy Go
bloc() {   # $1 = fichier : son texte dans un bloc
  echo; echo "\`$(basename "$1")\` :"; echo; echo '````text'; sed 's/[[:space:]]*$//' "$1"; echo '````'
}

echo "== Licences de $(wc -l < "$T/mods") modules" >&2
ERREURS=0
: > "$T/table"; : > "$T/textes"
while read -r path ver origine plateformes; do
  plateformes=$(echo "$plateformes" | sed 's/,$//')
  if [ "$origine" = local ]; then
    dir=$(GOFLAGS="-mod=mod -buildvcs=false" go list -m -f '{{.Replace.Dir}}' "$path")
    case $dir in /*) ;; *) dir="$PWD/$dir" ;; esac
    src="copie modifiée, dans ce dépôt : \`$(realpath --relative-to="$PWD" "$dir")\` (modifications décrites dans PATCHES.md) ; version d'origine : <https://proxy.golang.org/$(echappe "$path")/@v/$ver.zip>"
  else
    dir=$(go mod download -json "$path@$ver" | sed -n 's/^[[:space:]]*"Dir": "\(.*\)",$/\1/p')
    src="<https://proxy.golang.org/$(echappe "$path")/@v/$ver.zip>"
  fi
  [ -n "$dir" ] && [ -d "$dir" ] || { echo "❌ $path $ver : sources introuvables" >&2; ERREURS=1; continue; }
  mapfile -t fichiers < <(find "$dir" -maxdepth 1 -type f \( -iname 'LICEN[CS]E*' -o -iname 'COPYING*' -o -iname 'NOTICE*' -o -iname 'COPYRIGHT*' -o -iname 'PATENTS*' \) | sort)
  [ ${#fichiers[@]} -gt 0 ] || { echo "❌ $path $ver : aucun fichier de licence" >&2; ERREURS=1; continue; }
  spdx=""
  for f in "${fichiers[@]}"; do
    l=$(licence_de "$f")
    [ "$l" = GPL ] && { echo "❌ $path $ver : licence copyleft forte ($(basename "$f"))" >&2; ERREURS=1; }
    # NOTICE, COPYRIGHT et PATENTS accompagnent une licence sans en être une : reproduits, pas classés.
    # LICENSE-LOGO (modernc.org : image du dépôt, non compilée) et LICENSE-3RD-PARTY (récapitulatif) : reproduits aussi.
    case $(basename "$f") in NOTICE*|notice*|COPYRIGHT*|copyright*|PATENTS*|LICENSE-LOGO*|LICENSE-3RD-PARTY*) [ "$l" = "?" ] && continue ;; esac
    [ "$l" = "?" ] && { echo "❌ $path $ver : licence non reconnue ($(basename "$f"))" >&2; ERREURS=1; }
    case " $spdx " in *" $l "*) ;; *) spdx="${spdx:+$spdx }$l" ;; esac
  done
  [ -n "$spdx" ] || { echo "❌ $path $ver : aucune licence reconnue" >&2; ERREURS=1; }
  spdx=$(echo "$spdx" | sed 's/ /, /g')
  echo "| \`$path\` | $ver | $spdx | $plateformes |" >> "$T/table"
  {
    echo; echo "### \`$path\` $ver"; echo
    echo "Licence(s) : $spdx. Plateformes : $plateformes. Sources : $src"
    case "$spdx" in *MPL-2.0*)
      echo; echo "Les fichiers sous Mozilla Public License 2.0 sont distribués **sans modification** :"
      echo "leur forme source est disponible à l'adresse ci-dessus." ;;
    esac
    for f in "${fichiers[@]}"; do bloc "$f"; done
  } >> "$T/textes"
done < "$T/mods"

[ "$ERREURS" = 0 ] || { echo "❌ mentions non générées : corriger les écarts ci-dessus" >&2; exit 1; }

{
  cat <<'EOF'
# Composants de tiers — MailStone Notify Verify

Fichier généré par `scripts/mentions-tiers.sh` : ne pas l'éditer à la main.

MailStone Notify Verify, l'outil de vérification des dossiers de preuve de
MailStone Notify (la commande `msn-verify` et l'application de bureau
`msn-verify-desktop`), est publié par MailStone sous licence MIT (fichier
`LICENSE` du dépôt). Il intègre les composants de tiers ci-dessous, chacun sous
sa propre licence, que la présente notice ne restreint en rien. Ce fichier est
livré avec les exécutables et les installeurs, à côté de `SHA256SUMS`.

## Modules Go

Seuls les modules réellement compilés dans les exécutables livrés sont listés :
la commande pour Linux amd64 et arm64, macOS amd64 et arm64, Windows amd64 ;
l'application de bureau pour Linux amd64, Windows amd64 et macOS (amd64 et
arm64, exécutable universel).

| Module | Version | Licence(s) | Plateformes |
|---|---|---|---|
EOF
  cat "$T/table"
  cat <<'EOF'

La bibliothèque standard de Go et la chaîne de compilation sont sous licence
BSD-3-Clause (texte reproduit plus bas).

## Composants du système, appelés sans être distribués

L'application de bureau affiche son interface dans le composant web du système,
qu'elle ne distribue pas : **WebKitGTK 4.1** sous Linux (paquet
`libwebkit2gtk-4.1-0` de la distribution, licences LGPL-2.1 et BSD-2-Clause,
avec GTK 3 sous LGPL-2.1), **WebView2** sous Windows (environnement d'exécution
Microsoft Edge WebView2, présent sur un Windows à jour, conditions Microsoft),
**WebKit** sous macOS (fourni par le système). Le paquet Debian déclare ces
dépendances ; l'installeur Windows et l'image macOS n'en installent aucune.

## Textes des licences

### Bibliothèque standard de Go
EOF
  bloc "$(go env GOROOT)/LICENSE"
  cat "$T/textes"
} > "$T/sortie"

if [ "$VERIFIER" = 1 ]; then
  if cmp -s "$T/sortie" "$SORTIE"; then echo "✅ $SORTIE à jour ($(wc -l < "$T/mods") modules)"; exit 0; fi
  echo "❌ $SORTIE n'est pas à jour : lancer scripts/mentions-tiers.sh" >&2
  diff <(grep '^| ' "$SORTIE" 2>/dev/null) <(grep '^| ' "$T/sortie") >&2 || true
  exit 1
fi
cp "$T/sortie" "$SORTIE"
echo "✅ $SORTIE régénéré ($(wc -l < "$T/mods") modules)"
