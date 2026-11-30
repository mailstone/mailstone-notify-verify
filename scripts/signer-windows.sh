#!/usr/bin/env bash
# Signs the Windows files of a release with the code signing certificate of
# the publisher, from Linux:
#
#   scripts/signer-windows.sh poste              the tools and the certificate of the token, nothing is signed
#   scripts/signer-windows.sh signer <dossier>   sign the .exe of the directory, build the .msi again from the
#                                                signed application and sign it, rewrite SHA256SUMS
#   scripts/signer-windows.sh verifier <dossier> check the signatures and SHA256SUMS, nothing is written
#   scripts/signer-windows.sh publier vX.Y.Z     the draft release of the tag on GitHub: download, check, sign,
#                                                replace the files, check again, publish
#
# Why: Windows 11 (Smart App Control) refuses an unsigned program, and an
# installer whose program is unsigned installs but does not start. So the
# order matters: every .exe first, then the installer built from the signed
# application, then the installer itself.
#
# The private key never leaves the token of the certificate (PKCS#11): the
# release workflow cannot hold it, which is why it publishes a draft and this
# script, run by the holder of the certificate on their workstation, finishes
# the release. The PIN of the token, when it has one, is asked on the terminal
# and handed to the signing tool through the environment; `publier` asks for a
# GitHub token (contents: write on the repository) on the terminal,
# keeps it in a file of mode 600 for the time of the run and never prints it.
#
# Two tools on purpose: jsign signs (Java, it reads the token through the
# PKCS#11 provider of the JDK), osslsigncode verifies. osslsigncode 2.8 with
# libp11 0.4.12 (Ubuntu 24.04, Mint 22) crashes when the key is on a token,
# and a signature checked by the tool that wrote it proves less.
#
# Every signature is timestamped (RFC 3161) and then verified against the
# certificate authorities of the system: a signature whose chain is
# incomplete, whose timestamp is missing or whose signer is not the expected
# one stops the run before anything is replaced. A manifest (certificate,
# SHA-256 of each file before and after) is written beside the directory.
#
# Settings (environment):
#   MSNV_PKCS11_MODULE  PKCS#11 library of the token (searched under /opt and /usr/lib when unset)
#   MSNV_JSIGN          jsign: a command or a .jar (default: jsign of the PATH, else ~/.local/share/jsign/jsign-*.jar)
#   MSNV_SIGN_SUBJECT   organisation expected in the certificate (default MAILSTONE)
#   MSNV_KEY_ALIAS      name of the key on the token (default: the key of the certificate found)
#   MSNV_PIN            PIN of the token (default: asked on the terminal, empty when the token has none)
#   MSNV_TSA            timestamp authority (default http://time.certum.pl)
#   MSNV_CAFILE         trusted authorities (default /etc/ssl/certs/ca-certificates.crt)
#   MSNV_MANIFEST       manifest to write (default <dossier>/../signature-windows-<version>.txt)
#   MSNV_REPO           GitHub repository (default mailstone/mailstone-notify-verify)
set -euo pipefail

here=$(cd "$(dirname "$0")/.." && pwd)
pkg=mailstone-notify-verify
desktop=msn-verify-desktop-windows-amd64.exe
subject=${MSNV_SIGN_SUBJECT:-MAILSTONE}
tsa=${MSNV_TSA:-http://time.certum.pl}
cafile=${MSNV_CAFILE:-/etc/ssl/certs/ca-certificates.crt}
repo=${MSNV_REPO:-mailstone/mailstone-notify-verify}
api=${MSNV_API:-https://api.github.com}
version=$(sed -n 's/.*"productVersion": "\(.*\)".*/\1/p' "$here/wails.json")

# A Python virtual environment in the PATH hides the olefile of the system,
# which the installer build needs: the system one comes first then.
python3 -c "import olefile" 2>/dev/null || { /usr/bin/python3 -c "import olefile" 2>/dev/null && PATH=/usr/bin:$PATH; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

die() { echo "ERREUR : $*" >&2; exit 1; }
say() { echo "== $*"; }

need() {
    local missing=""
    for t in "$@"; do command -v "$t" >/dev/null || missing="$missing $t"; done
    [ -z "$missing" ] || die "outils absents :$missing (voir docs/signature-windows.md)"
}

module() {
    if [ -n "${MSNV_PKCS11_MODULE:-}" ]; then
        [ -f "$MSNV_PKCS11_MODULE" ] || die "MSNV_PKCS11_MODULE introuvable : $MSNV_PKCS11_MODULE"
        echo "$MSNV_PKCS11_MODULE"
        return
    fi
    local found
    found=$(find /opt/SimplySignDesktop /opt/proCertumSmartSign /usr/lib/SimplySignDesktop /usr/lib/x86_64-linux-gnu \
        -maxdepth 3 -iname '*simplysign*pkcs*.so*' 2>/dev/null | LC_ALL=C sort | head -1)
    [ -n "$found" ] || die "bibliothèque PKCS#11 du jeton introuvable : renseigner MSNV_PKCS11_MODULE"
    echo "$found"
}

# jsign runs the signing tool, whichever way it is installed.
jsign() {
    local j=${MSNV_JSIGN:-}
    if [ -z "$j" ]; then
        # type -P: the program of the PATH, not this function.
        j=$(type -P jsign || true)
        if [ -z "$j" ]; then
            j=$(ls "$HOME"/.local/share/jsign/jsign-*.jar 2>/dev/null | LC_ALL=C sort | tail -1)
        fi
    fi
    [ -n "$j" ] || die "jsign absent : voir docs/signature-windows.md"
    case $j in
    *.jar)
        [ -f "$j" ] || die "jsign introuvable : $j"
        java -jar "$j" "$@"
        ;;
    *) "$j" "$@" ;;
    esac
}

# token_chain writes $tmp/chain.pem (the signing certificate first, then its
# authorities up to the root, excluded) and $tmp/alias. The certificate is
# the one of the token whose subject names the organisation and which allows
# code signing; its authorities are fetched where it says they are published.
token_chain() {
    [ -s "$tmp/chain.pem" ] && return
    need keytool openssl curl
    local mod alias found=""
    mod=$(module)
    printf 'name = jeton\nlibrary = %s\n' "$mod" >"$tmp/p11.cfg"
    pin
    # The token is read the way the signing tool reads it: through the
    # PKCS#11 provider of the JDK. (pkcs11-tool crashes on some vendor
    # libraries.) The PIN goes through the environment, never a command line.
    set -- -keystore NONE -storetype PKCS11 -providerClass sun.security.pkcs11.SunPKCS11 -providerArg "$tmp/p11.cfg"
    if [ -n "$MSNV_PIN" ]; then set -- "$@" -storepass:env MSNV_PIN; else set -- "$@" -storepass ""; fi
    keytool -list "$@" >"$tmp/p11.out" 2>&1 </dev/null ||
        die "jeton illisible ($(grep -v '^$' "$tmp/p11.out" | tail -1)) : le logiciel du certificat est-il lancé et connecté ?"
    sed -n 's/, PrivateKeyEntry.*//p' "$tmp/p11.out" >"$tmp/aliases"
    [ -s "$tmp/aliases" ] || die "aucune clé sur le jeton : le logiciel du certificat est-il lancé et connecté ?"
    while IFS= read -r alias; do
        [ -z "${MSNV_KEY_ALIAS:-}" ] || [ "$alias" = "$MSNV_KEY_ALIAS" ] || continue
        keytool -exportcert -rfc -alias "$alias" "$@" >"$tmp/c.pem" 2>/dev/null </dev/null || continue
        openssl x509 -in "$tmp/c.pem" -noout -subject -nameopt RFC2253 | grep -q "O=$subject\(,\|\$\)" || continue
        openssl x509 -in "$tmp/c.pem" -noout -ext extendedKeyUsage 2>/dev/null | grep -q "Code Signing" || continue
        openssl x509 -in "$tmp/c.pem" -noout -checkend 0 >/dev/null || continue
        found=$alias
        break
    done <"$tmp/aliases"
    [ -n "$found" ] || die "aucun certificat de signature de code valide au nom de $subject sur le jeton"
    openssl x509 -in "$tmp/c.pem" -out "$tmp/leaf.pem"
    cp "$tmp/leaf.pem" "$tmp/chain.pem"
    cp "$tmp/leaf.pem" "$tmp/c.pem"
    echo "$found" >"$tmp/alias"

    local cur=$tmp/c.pem url n=0
    while [ $n -lt 4 ]; do
        n=$((n + 1))
        [ "$(openssl x509 -in "$cur" -noout -subject_hash)" = "$(openssl x509 -in "$cur" -noout -issuer_hash)" ] && break
        url=$(openssl x509 -in "$cur" -noout -ext authorityInfoAccess 2>/dev/null | sed -n 's/.*CA Issuers - URI:\(http[^ ]*\).*/\1/p' | head -1)
        [ -n "$url" ] || break
        curl -fsS --max-time 30 -o "$tmp/i$n.raw" "$url" || die "autorité du certificat injoignable : $url"
        openssl x509 -inform DER -in "$tmp/i$n.raw" -out "$tmp/i$n.pem" 2>/dev/null ||
            openssl x509 -inform PEM -in "$tmp/i$n.raw" -out "$tmp/i$n.pem" 2>/dev/null ||
            die "autorité du certificat illisible : $url"
        cur=$tmp/i$n.pem
        # The root stays out of the signature: the verifier has its own.
        [ "$(openssl x509 -in "$cur" -noout -subject_hash)" = "$(openssl x509 -in "$cur" -noout -issuer_hash)" ] && break
        cat "$cur" >>"$tmp/chain.pem"
    done
}

cert_lines() {
    openssl x509 -in "$tmp/leaf.pem" -noout -subject -issuer -serial -enddate -nameopt RFC2253 | sed 's/^/  /'
}

# check_one succeeds when the file carries a valid signature of the expected
# organisation, with a timestamp, chained to an authority of the system.
check_one() {
    local out
    out=$(osslsigncode verify -in "$1" -CAfile "$cafile" -TSA-CAfile "${MSNV_TSA_CAFILE:-$cafile}" 2>&1) || { echo "$out" | tail -5 >"$tmp/verify.err"; return 1; }
    echo "$out" >"$tmp/verify.out"
    echo "$out" | grep -q "^Signature verification: ok" || { echo "signature refusée" >"$tmp/verify.err"; return 1; }
    # The first certificate listed is the one of the signer.
    echo "$out" | sed -n "/^Signer's certificate:/,/Subject:/p" | grep -q "Subject: .*/O=$subject\(/\|\$\)" || { echo "signataire inattendu" >"$tmp/verify.err"; return 1; }
    if [ -n "$tsa" ]; then
        echo "$out" | grep -q "^[[:space:]]*Timestamp time:" || { echo "signature sans horodatage" >"$tmp/verify.err"; return 1; }
    fi
}

pin() {
    [ -n "${pin_asked:-}" ] && return
    pin_asked=1
    if [ -z "${MSNV_PIN+x}" ]; then
        printf 'Code PIN du jeton (vide si le jeton n’en demande pas), saisie masquée : ' >&2
        IFS= read -rs MSNV_PIN
        echo >&2
    fi
    export MSNV_PIN
}

sign_one() {
    local f=$1
    pin
    set -- --storetype PKCS11 --keystore "$tmp/p11.cfg" --alias "$(cat "$tmp/alias")" --certfile "$tmp/chain.pem" \
        --alg SHA-256 --replace --name "MailStone Notify Verify" --url https://www.mailstone.io
    [ -z "$MSNV_PIN" ] || set -- "$@" --storepass env:MSNV_PIN
    [ -z "$tsa" ] || set -- "$@" --tsmode RFC3161 --tsaurl "$tsa" --tsretries 3
    cp "$f" "$f.signed"
    jsign "$@" "$f.signed" >"$tmp/sign.log" 2>&1 || { tail -5 "$tmp/sign.log" >&2; rm -f "$f.signed"; die "signature de $(basename "$f") refusée"; }
    check_one "$f.signed" || die "signature de $(basename "$f") non valide : $(cat "$tmp/verify.err")"
    mv "$f.signed" "$f"
}

sums() {
    (cd "$1" && ls | grep -v -x SHA256SUMS | LC_ALL=C sort | xargs sha256sum >SHA256SUMS && sha256sum -c --quiet SHA256SUMS)
}

cmd_poste() {
    need osslsigncode keytool openssl curl jq wixl msibuild msiextract python3 java
    jsign --help >/dev/null 2>&1 || die "jsign absent ou inutilisable : voir docs/signature-windows.md"
    python3 -c "import olefile" 2>/dev/null || die "olefile absent (paquet python3-olefile)"
    say "outils présents"
    say "bibliothèque du jeton : $(module)"
    token_chain
    say "certificat de signature"
    cert_lines
    openssl x509 -in "$tmp/leaf.pem" -noout -checkend $((60 * 86400)) >/dev/null || echo "  ATTENTION : il expire dans moins de 60 jours"
    say "chaîne jointe aux signatures : $(grep -c BEGIN "$tmp/chain.pem") certificat(s)"
    say "poste prêt"
}

cmd_signer() {
    local dir=${1:-}
    [ -n "$dir" ] && [ -d "$dir" ] || die "dossier attendu"
    dir=$(cd "$dir" && pwd)
    need osslsigncode wixl msibuild msiextract sha256sum
    [ -n "$version" ] || die "productVersion absent de wails.json"
    [ -f "$dir/$desktop" ] || die "$desktop absent de $dir"
    local msi=$dir/$pkg-$version-x64.msi manifest
    manifest=${MSNV_MANIFEST:-$(dirname "$dir")/signature-windows-$version.txt}
    if [ -f "$dir/SHA256SUMS" ]; then
        (cd "$dir" && sha256sum -c --quiet SHA256SUMS) || die "SHA256SUMS ne correspond pas aux fichiers reçus : rien n'est signé"
        ls "$dir" | grep -q -x "$(basename "$msi")" || die "$(basename "$msi") absent : le dépôt n'est pas sur la version du dossier ($version)"
    fi
    token_chain
    say "certificat de signature"
    cert_lines
    {
        echo "Signature des fichiers Windows de MailStone Notify Verify $version"
        echo "Date : $(date -u +%Y-%m-%dT%H:%M:%SZ)"
        echo "Certificat :"
        cert_lines
        echo "Horodatage : ${tsa:-aucun}"
        echo "Signé par jsign, vérifié par $(osslsigncode --version 2>/dev/null | head -1 | sed 's/, using.*//')"
        echo
    } >"$tmp/manifest"

    local f before
    for f in "$dir"/*.exe; do
        before=$(sha256sum "$f" | cut -d' ' -f1)
        if check_one "$f"; then
            say "$(basename "$f") : déjà signé"
            echo "$(basename "$f") : déjà signé, $before" >>"$tmp/manifest"
            continue
        fi
        sign_one "$f"
        say "$(basename "$f") : signé"
        printf '%s\n  avant %s\n  après %s\n' "$(basename "$f")" "$before" "$(sha256sum "$f" | cut -d' ' -f1)" >>"$tmp/manifest"
    done

    before=absent
    [ ! -f "$msi" ] || before=$(sha256sum "$msi" | cut -d' ' -f1)
    "$here/scripts/build-msi.sh" "$dir/$desktop" "$tmp/out.msi" >"$tmp/msi.log" 2>&1 || { tail -5 "$tmp/msi.log" >&2; die "construction de l'installateur refusée"; }
    # The installer must carry the signed application, byte for byte.
    mkdir "$tmp/x" && (cd "$tmp/x" && msiextract "$tmp/out.msi" >/dev/null)
    local inner
    inner=$(find "$tmp/x" -name msn-verify-desktop.exe | head -1)
    [ -n "$inner" ] && cmp -s "$inner" "$dir/$desktop" || die "l'installateur ne contient pas l'application signée"
    sign_one "$tmp/out.msi"
    cp "$tmp/out.msi" "$msi"
    say "$(basename "$msi") : reconstruit avec l'application signée, puis signé"
    printf '%s\n  avant %s\n  après %s\n' "$(basename "$msi")" "$before" "$(sha256sum "$msi" | cut -d' ' -f1)" >>"$tmp/manifest"

    if [ -f "$dir/SHA256SUMS" ]; then
        sums "$dir"
        say "SHA256SUMS réécrit et contrôlé"
    fi
    cp "$tmp/manifest" "$manifest"
    say "manifeste : $manifest"
}

cmd_verifier() {
    local dir=${1:-} f bad=0 n=0
    [ -n "$dir" ] && [ -d "$dir" ] || die "dossier attendu"
    need osslsigncode sha256sum
    for f in "$dir"/*.exe "$dir"/*.msi; do
        [ -f "$f" ] || continue
        n=$((n + 1))
        if check_one "$f"; then
            echo "conforme      $(basename "$f")  ($(sed -n 's/^[[:space:]]*Timestamp time: //p' "$tmp/verify.out" | head -1))"
        else
            echo "NON CONFORME  $(basename "$f") : $(tr '\n' ' ' <"$tmp/verify.err")"
            bad=1
        fi
    done
    [ $n -gt 0 ] || die "aucun .exe ni .msi dans $dir"
    if [ -f "$dir/SHA256SUMS" ]; then
        (cd "$dir" && sha256sum -c --quiet SHA256SUMS) && echo "conforme      SHA256SUMS" || { echo "NON CONFORME  SHA256SUMS"; bad=1; }
    fi
    [ $bad -eq 0 ] || die "au moins un fichier n'est pas conforme"
    say "tout est signé par $subject et horodaté"
}

# gh METHOD URL [curl options]: the token only ever travels in the header
# file, never on a command line.
gh() {
    local m=$1 u=$2
    shift 2
    curl -fsS --max-time 600 -X "$m" -H @"$tmp/auth" -H "X-GitHub-Api-Version: 2022-11-28" -H "User-Agent: msn-verify-release" "$@" "$u"
}

fetch_assets() {
    local dest=$1 name url
    mkdir -p "$dest"
    gh GET "$api/repos/$repo/releases/$rid" -H "Accept: application/vnd.github+json" >"$tmp/rel.json"
    jq -r '.assets[] | [.name, .url] | @tsv' "$tmp/rel.json" >"$tmp/assets.tsv"
    while IFS=$'\t' read -r name url; do
        case $name in */* | .* | "") die "nom de fichier refusé dans la version : $name" ;; esac
        gh GET "$url" -L -H "Accept: application/octet-stream" -o "$dest/$name"
    done <"$tmp/assets.tsv"
}

cmd_publier() {
    local tag=${1:-}
    [[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "étiquette attendue, par exemple v1.1.0"
    [ "$tag" = "v$version" ] || die "le dépôt est en version $version, pas $tag"
    need curl jq git osslsigncode
    [ "$(git -C "$here" rev-parse HEAD)" = "$(git -C "$here" rev-parse "$tag^{commit}" 2>/dev/null)" ] ||
        die "le dépôt n'est pas sur l'étiquette $tag : git fetch --tags, puis git checkout $tag"
    [ -z "$(git -C "$here" status --porcelain --untracked-files=no)" ] || die "le dépôt a des modifications locales"
    local work=$here/dist/release-$tag
    [ ! -e "$work" ] || die "$work existe déjà : le déplacer ou le supprimer, puis relancer"
    token_chain

    printf 'Jeton GitHub (contents: write sur %s), saisie masquée : ' "$repo" >&2
    local token
    IFS= read -rs token
    echo >&2
    [ -n "$token" ] || die "jeton vide"
    (umask 077 && printf 'Authorization: Bearer %s\n' "$token" >"$tmp/auth")
    token=""

    gh GET "$api/repos/$repo/releases?per_page=30" -H "Accept: application/vnd.github+json" >"$tmp/rels.json" || die "API GitHub refusée (jeton ?)"
    rid=$(jq -r --arg t "$tag" '[.[] | select(.tag_name == $t)][0].id // empty' "$tmp/rels.json")
    [ -n "$rid" ] || die "aucune version $tag sur GitHub : le workflow de release a-t-il fini ?"
    [ "$(jq -r --arg t "$tag" '[.[] | select(.tag_name == $t)][0].draft' "$tmp/rels.json")" = true ] ||
        die "la version $tag est déjà publiée : ses fichiers ne se remplacent plus"

    say "téléchargement du brouillon $tag"
    fetch_assets "$work"
    [ -f "$work/SHA256SUMS" ] || die "SHA256SUMS absent du brouillon"
    cp "$work/SHA256SUMS" "$tmp/sums.before"
    cmd_signer "$work"

    say "remplacement des fichiers signés dans le brouillon"
    local upload name id
    upload=$(jq -r '.upload_url' "$tmp/rel.json" | sed 's/{.*//')
    # Only what the signature changed is replaced, then SHA256SUMS.
    for name in $(comm -13 <(LC_ALL=C sort "$tmp/sums.before") <(LC_ALL=C sort "$work/SHA256SUMS") | sed 's/^[0-9a-f]*  //') SHA256SUMS; do
        id=$(jq -r --arg n "$name" '.assets[] | select(.name == $n) | .id' "$tmp/rel.json")
        [ -z "$id" ] || gh DELETE "$api/repos/$repo/releases/assets/$id" >/dev/null
        gh POST "$upload?name=$name" -H "Content-Type: application/octet-stream" --data-binary @"$work/$name" >/dev/null
        echo "  $name"
    done

    say "contrôle de ce que GitHub sert"
    fetch_assets "$tmp/back"
    diff -r "$work" "$tmp/back" >/dev/null || die "les fichiers servis diffèrent des fichiers signés : la version reste en brouillon"
    cmd_verifier "$tmp/back"

    printf 'Publier la version %s ? Taper oui : ' "$tag" >&2
    local answer
    IFS= read -r answer
    [ "$answer" = oui ] || die "abandon : la version reste en brouillon, fichiers signés en place"
    echo '{"draft": false}' >"$tmp/patch.json"
    gh PATCH "$api/repos/$repo/releases/$rid" -H "Accept: application/vnd.github+json" -H "Content-Type: application/json" --data-binary @"$tmp/patch.json" | jq -r '"== publiée : " + .html_url'
    say "fichiers signés : $work"
}

case ${1:-} in
poste) cmd_poste ;;
signer) cmd_signer "${2:-}" ;;
verifier) cmd_verifier "${2:-}" ;;
publier) cmd_publier "${2:-}" ;;
*)
    sed -n '2,10p' "$0" | sed 's/^# \{0,1\}//'
    exit 2
    ;;
esac
