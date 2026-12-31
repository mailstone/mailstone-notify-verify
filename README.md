<p align="center">
  <img src="docs/assets/mailstone-logo.png" alt="MailStone" width="120" />
</p>

# MailStone Notify Verify

![Licence](https://img.shields.io/badge/licence-MIT-green)
![Go](https://img.shields.io/badge/go-1.26+-00ADD8?logo=go)

Vérifie, **sans MailStone**, le dossier de preuve d'une campagne MailStone Notify (notifications et avis envoyés par courriel). · Verifies a MailStone Notify campaign proof **without MailStone**. [English below](#english).

---

## Français

### Ce que c'est

Quand une campagne MailStone Notify est clôturée, son destinataire reçoit un dossier de preuve : chaque message tel qu'il a été remis au relais, les faits de son émission et de son acheminement, leurs empreintes, les arbres de Merkle qui les regroupent, les jetons d'horodatage RFC 3161 d'une autorité qualifiée et les transactions Stellar qui ancrent chaque racine. Cet outil refait toute la preuve à partir de ce dossier.

Il est **indépendant par construction** : il réimplémente les formats publiés (message, feuille, arbre, archive) à partir de leur description et ne partage aucun code avec le service qui a envoyé la campagne. Il travaille **hors ligne** ; le seul accès réseau possible, la consultation de la blockchain Stellar, n'a lieu que si vous le demandez (`--stellar`). Rien ne sort de votre poste.

Il existe sous deux formes, sur le même moteur : l'application de bureau **MailStone Notify Verify** (`msn-verify-desktop`, Windows, macOS et Linux : on dépose l'archive, lue en place sans extraction, on lit le verdict, on enregistre les documents ou on imprime l'écran ; l'arbre de chaque fait se dessine dans la fiche du destinataire ; un calculateur d'empreinte SHA-256 (fichier ou texte collé) est à portée de main ; un interrupteur « Mode avancé » montre les détails techniques) et la ligne de commande `msn-verify`, pour l'audit scripté. Les deux produisent les mêmes documents.

### Ce que vous avez reçu

À la clôture, MailStone Notify remet deux archives, nommées d'après l'identifiant de la campagne :

| Archive | Pour qui | Contenu |
|---|---|---|
| `<campagne>-synthese.zip` | la personne qui décide | `LISEZ-MOI.pdf`, `rapport.pdf` (rapport de campagne **cacheté électroniquement** par MailStone), `resultat.csv` (votre fichier d'origine, complété du statut de chaque ligne) |
| `<campagne>-preuve.zip` | la personne qui vérifie | tout ce qu'il faut pour refaire la preuve : `preuve.csv`, `trees.csv`, `tsa/*.tsr`, `opening.json`, `closing.json`, `rapport.pdf`, `resultat.csv`, `messages/`, `pieces/`, `recu/`, `GUIDE-TECHNIQUE.md` |

Le fichier `GUIDE-TECHNIQUE.md`, écrit dans chaque archive de preuve, décrit la même vérification pas à pas, y compris sans cet outil.

### Installer

Application de bureau : chaque [release](../../releases) publie un paquet Debian/Ubuntu `mailstone-notify-verify_<version>_amd64.deb` (application et commande, menu des applications, « Ouvrir avec » des archives zip), un installeur Windows `mailstone-notify-verify-<version>-x64.msi` (par machine, menu Démarrer) et une image disque macOS `mailstone-notify-verify-<version>-macos.dmg` (exécutable universel, signature ad hoc : clic droit puis « Ouvrir » au premier lancement), ainsi que les exécutables seuls, sans installation (`msn-verify-desktop-linux-amd64`, `msn-verify-desktop-windows-amd64.exe`). Sous Linux, la bibliothèque WebKitGTK 4.1 doit être présente (paquet `libwebkit2gtk-4.1-0`, que le paquet `.deb` déclare) ; sous Windows, WebView2 l'est sur Windows 10 et 11 à jour. L'installeur et les exécutables Windows portent la signature d'éditeur « MAILSTONE », horodatée : si Windows demande une confirmation, vérifiez que l'éditeur affiché est bien « MAILSTONE ». Les fichiers Linux et macOS ne sont pas signés. Comparez l'empreinte du fichier reçu au `SHA256SUMS` de la release ; l'écran « À propos » affiche celle de l'exécutable en cours.

Ligne de commande : un seul fichier exécutable par système, sans installation ni dépendance : Linux (x86-64, ARM 64), macOS (Intel, Apple Silicon), Windows (x86-64), publié dans la même release (`msn-verify-<système>-<architecture>`) ; ou depuis les sources :

```
go build -ldflags "-X main.version=<version>" ./cmd/msn-verify
```

### Utiliser

```
msn-verify bundle <dossier|zip> [--messages DIR] [--stellar] [--horizon URL] [--out proces-verbal.pdf]
msn-verify line   <dossier|zip> <ms_id> [--messages DIR] [--eml message.eml] [--stellar] [--horizon URL] [--out preuve.pdf]
msn-verify version
```

`<dossier|zip>` est l'archive de preuve, donnée telle quelle ou déjà décompressée. Une archive est lue en place, sans rien extraire sur le disque, quelle que soit sa taille ; son empreinte SHA-256 est consignée dans le procès-verbal. Les fichiers lus en entier (jetons, enregistrements, rapport, messages, pièces) sont plafonnés à 256 Mo chacun ; le fichier de preuve et le fichier de résultat sont lus en flux.

**Vérifier toute la campagne** :

```
msn-verify bundle 3f2a9c1e-…-preuve.zip --stellar
```

`bundle` recalcule chaque feuille de `preuve.csv`, reconstruit chaque arbre de `trees.csv` (feuille de chaînage à l'index 0, chaîne vers le jeton précédent), ouvre chaque jeton `.tsr` (signature CMS, RSASSA-PSS compris ; usage timeStamping ; empreinte signée = racine ; chaîne jusqu'à une autorité reconnue), contrôle `opening.json` et `closing.json` (dont les empreintes des fichiers livrés), vérifie le cachet électronique de `rapport.pdf` et les fichiers qu'il nomme, et, avec `--stellar`, confirme le mémo de chaque transaction auprès d'un serveur Horizon. Quand les messages sont dans le dossier, chaque message est reconstitué (corps des pièces jointes repris de `pieces/`, base64 sur 76 colonnes, CRLF), son SHA-256 comparé à `message_hash`, son destinataire, ses identifiants et ses pièces comparés à la ligne ; `recu/` et `pieces.csv` sont comparés à la feuille d'ouverture. Une feuille d'ouverture de version 2 (`mailstone-notify/open/v2`) scelle en plus l'empreinte du fichier d'origine remis par le client (`original_sha256`) : la sortie et le procès-verbal la relèvent, à comparer au `sha256sum` de ce fichier, qui n'est pas dans l'archive. Un `opening.json` ou un `closing.json` dont le préfixe ou la liste des champs n'est pas celui publié est refusé. Sans eux, `message_hash` est pris tel que la preuve l'inscrit, et la sortie le dit.

Le compte rendu se termine par `VERDICT  conforme` ou `VERDICT  NON CONFORME`, avec la liste des écarts. Code de sortie 0 si tout est cohérent, 1 sinon, 2 sur une erreur d'usage.

**Vérifier un destinataire** :

```
msn-verify line 3f2a9c1e-…-preuve/ 3f2a9c1e-0000042 --stellar
```

`line` fait la même chose pour une ligne et écrit son document de preuve (message, faits, feuilles, chemins de Merkle, jetons, transactions, faits d'exécution) et, quand les messages sont là, le message exact (`msn-verify-<ms_id>-<date>.eml`, ou `--eml`). Un message reconstitué qui ne correspond pas à `message_hash` n'est jamais écrit. Quand une ligne porte un refus puis une remise (le serveur du destinataire a d'abord refusé, puis accepté une nouvelle tentative), les deux feuilles, de remise et corrective, sont vérifiées et datées.

**Vérifier la synthèse seule** : donnée à `bundle`, l'archive `<campagne>-synthese.zip` est contrôlée pour ce qu'elle peut prouver par elle-même, le cachet électronique de `rapport.pdf` et les fichiers qu'il nomme. La preuve elle-même se vérifie sur l'archive de preuve.

**Documents produits.** Chaque exécution écrit un PDF dans le répertoire courant, `msn-verify-<identifiant>-<date>.pdf` sauf `--out` : le procès-verbal d'une campagne (verdict, faits d'exécution, résultat par arbre, SHA-256 de chaque fichier du dossier) ou le document de preuve d'une ligne. Sans `--horizon`, le réseau nommé dans `trees.csv` choisit le serveur Horizon (public ou testnet). `--tsa-anchors fichier.pem` ajoute des autorités d'horodatage de confiance à celles intégrées (les autorités Uanataca de la liste de confiance eIDAS).

### Ce qui est vérifié, dans l'ordre

1. **Messages** : reconstitution octet pour octet et comparaison avec `message_hash`, destinataire, identifiants, pièces.
2. **Feuilles** : chaque feuille d'émission, de remise et corrective recalculée à partir des faits inscrits.
3. **Arbres** : chaque racine reconstruite, chaînage vers l'arbre précédent.
4. **Jetons d'horodatage** : signature, usage, empreinte couverte, chaîne de certification.
5. **Ouverture et clôture** : ce qui devait être envoyé, ce qui a été livré, empreintes des fichiers.
6. **Cachet** du rapport et fichiers nommés sous le cachet.
7. **Stellar**, sur demande : mémo de chaque transaction = racine de son arbre.
8. **Fichier de résultat** : le statut et la date de chaque ligne lus par le client sont ceux que les faits prouvés établissent ; aucune ligne manquante ; nombre de lignes annoncé à l'ouverture.
9. **Ordre des horodatages** : ouverture, puis les séquences de chaque étape, puis la clôture.

Ce que l'outil ne vérifie pas, et le dit : la révocation des certificats (hors ligne), la chaîne du certificat de cachet jusqu'à une autorité (le rapport est lié à la feuille de clôture ancrée), la blockchain Stellar sans demande explicite, et le fait que le destinataire ait ouvert ou lu le message.

### Structure du dépôt

```
main.go, app.go         l'application de bureau (Wails) : fenêtre, liaisons avec la page
frontend/               la page de l'application : index.html, app.js, i18n.js (FR, EN), style.css
build/                  icônes et ressources de construction (Windows, Linux, macOS)
cmd/msn-verify/         la commande : analyse des arguments, affichage
internal/testbundle/    dossier de preuve synthétique et autorité d'horodatage de test, pour les tests seulement
internal/verify/        le moteur commun à la commande et à l'application de bureau : ouverture d'un dossier
                        ou d'une archive, vérification d'une campagne, d'une synthèse ou d'une ligne, recherche,
                        préparation des documents
internal/bundle/        lecture du dossier de preuve et contrôles (feuilles, arbres, jetons, cachet, clôture, messages)
internal/leafv/ merklev/ msgv/ tsav/ sealv/ stellarv/   feuilles, Merkle, messages, RFC 3161, cachet PDF, Horizon
internal/pdfv/          procès-verbal et document de preuve
scripts/mentions-tiers.sh   régénère THIRD-PARTY-NOTICES.md
scripts/build-deb.sh, build-msi.sh, build-dmg.sh   paquet Debian, installeur Windows (wixl), image disque macOS
.github/workflows/      ci.yml (tests à chaque poussée), release.yml (release GitHub sur une étiquette v*)
```

Tests : `make test` rejoue la chaîne complète sur un dossier de preuve synthétique construit par les tests (`internal/testbundle`, adresses `example.test`, autorité d'horodatage de test reconnue par le processus de test seulement) : dossier conforme, cinq altérations refusées, archive zip, commande ; `MSNV_REAL_BUNDLE=<dossier>` rejoue aussi sur un dossier réel. La commande ne dépend d'aucune bibliothèque graphique et se compile sans cgo pour les cinq cibles ; seule l'application de bureau a besoin de GTK et WebKitGTK sous Linux.

### Construire et publier

`make build-linux`, `make build-windows` (compilation croisée depuis Linux), `make cli` (les cinq exécutables de la commande), `make deb` (dpkg-deb), `make msi` (paquets `wixl`, `msitools` et `python3-olefile` d'Ubuntu 22.04), `make build-darwin` puis `make dmg` sur un Mac ; `make build-all` enchaîne tout sauf macOS et écrit `SHA256SUMS` dans `dist/`. La CLI Wails vient de `make tools` (`ci/wails-cli`). La version s'écrit à un seul endroit, `info.productVersion` de `wails.json` ; `make check-version` vérifie que `CHANGELOG.md` et l'étiquette git la portent.

Chaque étiquette `vX.Y.Z` poussée déclenche `.github/workflows/release.yml` : construction sur Ubuntu 22.04 (Linux, Windows, installeurs) et macOS 15 (image disque), mentions des tiers vérifiées, `SHA256SUMS` sur l'ensemble, release GitHub dont les notes sont la section correspondante du `CHANGELOG.md`. `.github/workflows/ci.yml` rejoue vérification de version, mentions des tiers, `go vet` et tests à chaque poussée. Les actions GitHub sont épinglées par empreinte de commit.

### Mentions des tiers, sécurité, licence

`THIRD-PARTY-NOTICES.md` liste les modules Go compilés dans les exécutables livrés, avec le texte de leur licence ; il est livré avec eux. Après un changement de dépendance, lancez `scripts/mentions-tiers.sh` et validez le fichier ; la construction de release lance `scripts/mentions-tiers.sh --verifier` et échoue s'il n'est plus à jour.

Pour signaler une faiblesse de l'outil, écrivez à `contact@mailstone.fr` plutôt que d'ouvrir un ticket public (`SECURITY.md`).

Publié sous licence **MIT** (fichier `LICENSE`) : un outil de vérification remis à des tiers doit pouvoir être lu, compilé et audité par eux.

---

## English

### What it is

When a MailStone Notify campaign is closed, its recipient gets a proof bundle: every message as it was handed to the relay, the facts of its emission and delivery, their hashes, the Merkle trees that gather them, the RFC 3161 timestamp tokens of a qualified authority and the Stellar transactions anchoring every root. This tool redoes the whole proof from that bundle.

It is **independent by construction**: it re-implements the published formats (message, leaf, tree, archive) from their description and shares no code with the service that sent the campaign. It works **offline**; the only possible network access, reading the Stellar blockchain, happens only when asked (`--stellar`). Nothing leaves your computer.

It comes in two forms, on the same engine: the desktop application **MailStone Notify Verify** (`msn-verify-desktop`, Windows, macOS and Linux: drop the archive, read in place without extraction, read the verdict, save the documents or print the screen; the tree of every fact is drawn in the recipient's card; a SHA-256 checksum calculator (file or pasted text) is at hand; an "Advanced mode" switch shows the technical details) and the command `msn-verify`, for scripted audits. Both produce the same documents.

### What you received

At closing, MailStone Notify hands over two archives, named after the campaign identifier:

| Archive | For whom | Content |
|---|---|---|
| `<campaign>-synthese.zip` | the decision maker | `LISEZ-MOI.pdf`, `rapport.pdf` (the campaign report, **electronically sealed** by MailStone), `resultat.csv` (your original file with the status of every line) |
| `<campaign>-preuve.zip` | the verifier | everything needed to redo the proof: `preuve.csv`, `trees.csv`, `tsa/*.tsr`, `opening.json`, `closing.json`, `rapport.pdf`, `resultat.csv`, `messages/`, `pieces/`, `recu/`, `GUIDE-TECHNIQUE.md` |

`GUIDE-TECHNIQUE.md`, written into every proof archive, describes the same verification step by step, with or without this tool.

### Install

Desktop application: every [release](../../releases) publishes a Debian/Ubuntu package `mailstone-notify-verify_<version>_amd64.deb` (application and command, application menu, "Open with" of zip archives), a Windows installer `mailstone-notify-verify-<version>-x64.msi` (per machine, Start menu) and a macOS disk image `mailstone-notify-verify-<version>-macos.dmg` (universal executable, ad hoc signature: right-click then "Open" the first time), as well as the bare executables, no installation (`msn-verify-desktop-linux-amd64`, `msn-verify-desktop-windows-amd64.exe`). On Linux the WebKitGTK 4.1 library must be present (`libwebkit2gtk-4.1-0` package, declared by the `.deb`); on Windows, WebView2 is there on up-to-date Windows 10 and 11. The Windows installer and executables carry the timestamped publisher signature "MAILSTONE": if Windows asks for confirmation, check that the publisher shown is "MAILSTONE". Linux and macOS files are not signed. Compare the digest of the file you received with the `SHA256SUMS` of the release; the "About" screen shows the digest of the running executable.

Command: one executable per system, no installation, no dependency: Linux (x86-64, ARM 64), macOS (Intel, Apple Silicon), Windows (x86-64), published in the same release (`msn-verify-<system>-<architecture>`); or from source:

```
go build -ldflags "-X main.version=<version>" ./cmd/msn-verify
```

### Use

```
msn-verify bundle <dir|zip> [--messages DIR] [--stellar] [--horizon URL] [--out proces-verbal.pdf]
msn-verify line   <dir|zip> <ms_id> [--messages DIR] [--eml message.eml] [--stellar] [--horizon URL] [--out proof.pdf]
msn-verify version
```

`<dir|zip>` is the proof archive, as the archive itself or as the folder it was unzipped into. An archive is read in place, nothing is extracted on disk, whatever its size; its SHA-256 is recorded in the procès-verbal. Files read whole (tokens, records, report, messages, attachments) are capped at 256 MB each; the proof file and the result file are streamed.

**Verify the whole campaign**: `msn-verify bundle <campaign>-preuve.zip --stellar`. `bundle` recomputes every leaf of `preuve.csv`, rebuilds every tree of `trees.csv` (link leaf at index 0, chain to the previous token), opens every `.tsr` token (CMS signature, RSASSA-PSS included; timeStamping usage; signed imprint = root; chain up to a trusted authority), checks `opening.json` and `closing.json` (including the hashes of the delivered files), verifies the electronic seal of `rapport.pdf` and the files it names, and with `--stellar` confirms the memo of every transaction on a Horizon server. When the messages are in the bundle, every message is rebuilt (attachment bodies put back from `pieces/`, base64 on 76 columns, CRLF), its SHA-256 compared with `message_hash`, its recipient, identifiers and attachments with the row; `recu/` and `pieces.csv` are compared with the opening leaf. Without them, `message_hash` is taken as the proof file states it, and the output says so. The account ends with `VERDICT  conforme` or `VERDICT  NON CONFORME` and the list of discrepancies. Exit code 0 when everything is consistent, 1 otherwise, 2 on a usage error.

**Verify one recipient**: `msn-verify line <campaign>-preuve/ <ms_id> --stellar`. `line` does the same for one line and writes its proof document (message, facts, leaves, Merkle paths, tokens, transactions, execution facts) and, when the messages are at hand, the exact message (`msn-verify-<ms_id>-<date>.eml`, or `--eml`). A rebuilt message that does not match `message_hash` is never written out. When a line carries a refusal then a delivery (the recipient's server first refused, then accepted a retry), both the delivery leaf and the corrective leaf are verified and dated.

**Verify the summary alone**: given to `bundle`, `<campaign>-synthese.zip` is checked for what it can prove on its own, the electronic seal of `rapport.pdf` and the files it names. The proof itself needs the proof archive.

**Documents.** Every run writes a PDF in the current directory, `msn-verify-<id>-<date>.pdf` unless `--out` names it: the procès-verbal of a campaign (verdict, execution facts, per-tree results, SHA-256 of every file of the folder) or the proof document of a line. Without `--horizon`, the network named in `trees.csv` picks the Horizon server (public or testnet). `--tsa-anchors file.pem` trusts additional timestamping authorities besides the built-in ones (the Uanataca authorities of the eIDAS trusted list).

### What is checked, in order

1. **Messages**: byte-for-byte rebuild and comparison with `message_hash`, recipient, identifiers, attachments.
2. **Leaves**: every emission, delivery and corrective leaf recomputed from the recorded facts.
3. **Trees**: every root rebuilt, chain to the previous tree.
4. **Timestamp tokens**: signature, usage, covered imprint, certificate chain.
5. **Opening and closing**: what was to be sent, what was delivered, file hashes.
6. **Seal** of the report and the files named under it.
7. **Stellar**, on request: the memo of every transaction equals the root of its tree.
8. **Result file**: the status and date of every line the customer reads are the ones the proven facts establish; no line missing; line count as announced at opening.
9. **Order of the timestamps**: opening, then the sequences of each stage, then closing.

What the tool does not verify, and says so: certificate revocation (offline), the chain of the seal certificate up to an authority (the report is bound to the anchored closing leaf), the Stellar blockchain without an explicit request, and whether the recipient opened or read the message.

### Repository layout

```
main.go, app.go         the desktop application (Wails): window, bindings with the page
frontend/               the application's page: index.html, app.js, i18n.js (FR, EN), style.css
build/                  icons and build resources (Windows, Linux, macOS)
cmd/msn-verify/         the command: argument parsing, printing
internal/testbundle/    synthetic proof bundle and test timestamping authority, for the tests only
internal/verify/        the engine shared by the command and the desktop application: opening a folder or an
                        archive, verifying a campaign, a summary or one line, searching, preparing the documents
internal/bundle/        reading the proof bundle and its checks (leaves, trees, tokens, seal, closing, messages)
internal/leafv/ merklev/ msgv/ tsav/ sealv/ stellarv/   leaves, Merkle, messages, RFC 3161, PDF seal, Horizon
internal/pdfv/          procès-verbal and proof document
scripts/mentions-tiers.sh   regenerates THIRD-PARTY-NOTICES.md
scripts/build-deb.sh, build-msi.sh, build-dmg.sh   Debian package, Windows installer (wixl), macOS disk image
.github/workflows/      ci.yml (tests on every push), release.yml (GitHub release on a v* tag)
```

Tests: `make test` replays the whole chain on a synthetic proof bundle built by the tests (`internal/testbundle`, `example.test` addresses, a test timestamping authority trusted by the test process only): compliant bundle, five tamperings refused, zip archive, command; `MSNV_REAL_BUNDLE=<folder>` also replays on a real bundle. The command depends on no graphical library and builds without cgo for the five targets; only the desktop application needs GTK and WebKitGTK on Linux.

### Build and release

`make build-linux`, `make build-windows` (cross-compiled from Linux), `make cli` (the five command executables), `make deb` (dpkg-deb), `make msi` (Ubuntu 22.04 packages `wixl`, `msitools` and `python3-olefile`), `make build-darwin` then `make dmg` on a Mac; `make build-all` chains everything but macOS and writes `SHA256SUMS` in `dist/`. The Wails CLI comes from `make tools` (`ci/wails-cli`). The version is written in one place, `info.productVersion` of `wails.json`; `make check-version` checks that `CHANGELOG.md` and the git tag carry it.

Every pushed `vX.Y.Z` tag triggers `.github/workflows/release.yml`: builds on Ubuntu 22.04 (Linux, Windows, installers) and macOS 15 (disk image), third-party notices checked, `SHA256SUMS` over everything, a GitHub release whose notes are the matching section of `CHANGELOG.md`. `.github/workflows/ci.yml` replays the version check, the notices, `go vet` and the tests on every push. GitHub actions are pinned by commit digest.

### Third-party notices, security, licence

`THIRD-PARTY-NOTICES.md` lists the Go modules compiled into the released binaries, with the text of their licences, and ships with them. After a dependency change, run `scripts/mentions-tiers.sh` and commit the file; the release build runs `scripts/mentions-tiers.sh --verifier` and fails when it is out of date.

To report a weakness of the tool, write to `contact@mailstone.fr` rather than opening a public issue (`SECURITY.md`).

Released under the **MIT** licence (`LICENSE` file): a verification tool handed to third parties must be readable, buildable and auditable by them.
