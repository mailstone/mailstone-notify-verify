# Signature des fichiers Windows

Windows 11 (Contrôle intelligent des applications) refuse un programme non signé. Chaque version publie donc ses
fichiers Windows signés par le certificat de signature de code de MailStone et horodatés : les exécutables
`msn-verify-desktop-windows-amd64.exe` et `msn-verify-windows-amd64.exe`, et l'installateur
`mailstone-notify-verify-<version>-x64.msi`, reconstruit à partir de l'application signée.

La clé privée du certificat ne quitte pas son jeton (PKCS#11) : le workflow de release ne peut pas la détenir. Il
publie la version **en brouillon** ; le titulaire du certificat la termine depuis son poste avec
`scripts/signer-windows.sh`.

## Poste de signature (Linux)

| Outil | Rôle | Installation |
|---|---|---|
| logiciel du jeton | rend le certificat et sa clé visibles en PKCS#11 | fourni par l'autorité du certificat |
| `jsign` 7.6 ou plus récent, Java 17 ou plus récent (JDK : `keytool` lit le certificat du jeton) | signe | `.jar` de <https://github.com/ebourg/jsign/releases> dans `~/.local/share/jsign/`, ou paquet `jsign` |
| `osslsigncode` | vérifie chaque signature | `apt install osslsigncode` |
| `wixl`, `msibuild`, `msiextract`, `olefile` | reconstruisent l'installateur | `apt install wixl msitools python3-olefile` |
| `curl`, `jq`, `git` | mode `publier` | `apt install curl jq git` |

Deux outils, à dessein : `osslsigncode` 2.8 avec `libp11` 0.4.12 (Ubuntu 24.04, Mint 22) plante quand la clé est
sur un jeton, et une signature contrôlée par un autre outil que celui qui l'a posée prouve davantage.

Contrôle du poste, sans rien signer : le logiciel du jeton lancé et connecté,

```sh
scripts/signer-windows.sh poste
```

affiche le certificat trouvé (sujet, autorité, numéro de série, fin de validité) et le nombre de certificats joints
aux signatures. Si la bibliothèque du jeton n'est pas trouvée, la donner dans `MSNV_PKCS11_MODULE`.

## Publier une version

1. Fusionner la version sur `main`, poser l'étiquette `vX.Y.Z` : le workflow construit tout et crée la version en
   brouillon, fichiers Windows non signés.
2. Sur le poste de signature, dépôt sur l'étiquette (`git fetch --tags && git checkout vX.Y.Z`), logiciel du jeton
   connecté :

   ```sh
   scripts/signer-windows.sh publier vX.Y.Z
   ```

   Le script demande un jeton GitHub (`contents: write` sur le dépôt, saisie masquée, jamais écrit ailleurs que dans
   un fichier temporaire du temps de l'exécution) et le code PIN du jeton s'il en a un. Il télécharge le brouillon,
   contrôle `SHA256SUMS`, signe les exécutables, reconstruit et signe l'installateur, réécrit `SHA256SUMS`,
   remplace les fichiers dans le brouillon, retélécharge le tout et le recontrôle, puis demande de taper `oui`
   avant de publier.
3. Les fichiers signés restent dans `dist/release-vX.Y.Z/` et le manifeste (certificat, empreintes avant et après)
   dans `dist/signature-windows-<version>.txt`.

Un arrêt avant le `oui` laisse la version en brouillon. Une version publiée ne se remplace plus : on publie la
suivante.

## Signer ou vérifier un dossier

```sh
scripts/signer-windows.sh signer <dossier>     # signe sur place, réécrit SHA256SUMS s'il existe
scripts/signer-windows.sh verifier <dossier>   # n'écrit rien
```

`verifier` rend « conforme » quand la signature est valide, au nom de l'organisation attendue, horodatée et chaînée
à une autorité du système. Sous Windows, le même contrôle : `signtool verify /pa /v <fichier>`.

## Réglages

Variables d'environnement, toutes facultatives : `MSNV_PKCS11_MODULE`, `MSNV_JSIGN`, `MSNV_SIGN_SUBJECT`
(`MAILSTONE`), `MSNV_KEY_ALIAS`, `MSNV_PIN`, `MSNV_TSA` (`http://time.certum.pl`), `MSNV_CAFILE`, `MSNV_MANIFEST`,
`MSNV_REPO`. Leur sens est en tête du script.
