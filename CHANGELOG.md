# Journal des modifications

Format inspiré de [Keep a Changelog](https://keepachangelog.com/fr/1.1.0/) ; numérotation [SemVer](https://semver.org/lang/fr/).

## [Non publié]

## [1.3.0] — 2026-12-31

### Ajouté

- **Liste d'opposition d'une campagne par SMS** : quand le journal de campagne dit quelle liste d'opposition du
  prestataire SMS a été lue (événement `sms_optout_list`), l'outil recoupe trois éléments : le nombre de lignes
  écartées que l'événement annonce, les lignes de `preuve.csv` dont les feuilles portent ce motif, et le fichier
  `oppositions.csv` de l'archive. Un numéro, un motif ou un nombre de lignes qui diffère, un fichier absent ou en
  trop rendent l'archive non conforme. Le résumé et le procès-verbal donnent le prestataire, la date de lecture de
  la liste, son nombre de numéros et son empreinte. Une archive produite avant cet événement reste vérifiée comme
  avant.

## [1.2.1] — 2026-12-30

### Ajouté

- **Groupe de production de MOA Network intégré à l'outil** : la clé publique du groupe `secret-notify-prod`
  (empreinte SHA-256 `b2d5c4af1bf10d18eb50a0c6610a5aa6d6a0ef3ba1c047845203b16a065b9376`) est désormais reconnue
  sans réglage. Une archive dont les codes ont été créés par ce groupe n'est plus déclarée non conforme pour ce
  motif ; le résumé, l'application et le procès-verbal nomment le groupe et disent que sa clé est intégrée à
  l'outil. `--moa-group-keys` et le réglage « Clés de groupe supplémentaires » restent réservés aux groupes d'essai.

## [1.2.0] — 2026-12-13

### Ajouté

- **Campagnes de codes et de documents confidentiels** : quand l'archive contient `codes.csv` et `codes.json`,
  l'outil vérifie aussi la preuve de ces secrets. Un dépôt dit ce que porte son lien (`content` : un code, un
  document, ou les deux), l'empreinte du document remis (`document_sha256`, à comparer au fichier que
  l'émetteur détient) et la taille du chiffré (`sealed_size`). Chaque dépôt (`mailstone-notify/secret-deposit/v1`) et chaque événement de lecture
  (`mailstone-notify/secret-reading/v1`) est recalculé et retrouvé à sa place dans son arbre (étape `secret`,
  chaînée, horodatée et ancrée comme les autres). Le dépôt est rapproché du message de sa ligne ; l'événement de
  lecture, de son dépôt. L'empreinte de chaque événement du journal des lectures est recalculée
  (`msn-secret/journal:v1`) et sa signature Ed25519 vérifiée avec la clé publiée dans `codes.json` ; deux
  événements consécutifs doivent se chaîner ; aucun lien n'est lu plus de fois qu'autorisé ni après son
  échéance ; chaque ligne émise a son dépôt. Le résumé, l'application et le procès-verbal comptent les dépôts,
  les événements par nature et les liens lus, et donnent l'empreinte de la clé du journal. Un dossier sans
  codes se vérifie comme avant.
- **Campagnes par SMS** : une archive dont la feuille d'ouverture porte le préfixe `mailstone-notify/sms-open/v1`
  est celle d'une campagne envoyée par SMS. Ses lignes portent les feuilles `mailstone-notify/sms-emission/v1` et
  `mailstone-notify/sms-delivery/v1`, recalculées et retrouvées dans leurs arbres comme celles d'un courriel. Un
  SMS n'a pas de fichier de message : son texte est dans `preuve.csv` (colonne `text`). L'outil vérifie que le
  SHA-256 de ce texte est le `text_hash` de la feuille d'émission, recompte ses segments dans l'alphabet
  GSM 03.38 (160 unités pour un segment, 153 par segment au-delà, deux unités pour un caractère de la table
  d'extension) et les compare aux segments scellés, au plafond de la feuille d'ouverture (`max_segments`) et à
  la colonne `ms_segments` du fichier de résultat ; l'émetteur affiché est celui de l'ouverture. La liste et le
  texte de `recu/` sont comparés à la feuille d'ouverture. Le fichier de résultat se lit avec les statuts d'un
  SMS (« Remis », « Non remis », « Non remis dans le délai », « Sans statut de l'opérateur », « Refusé par le
  prestataire SMS », « Non envoyé »). La preuve d'une ligne, son dossier technique, la recherche, les
  statistiques et le procès-verbal parlent du numéro, du texte et de la remise. « Remis » rapporte ce que
  l'opérateur du destinataire a déclaré ; la preuve ne dit rien de la lecture du SMS.
- **Empreintes reçues par l'émetteur** (codes créés par le réseau) : contrôle facultatif, à part de la liste des
  contrôles de l'archive. L'application ne cherche plus de fichier à côté de l'archive : l'émetteur dépose dans
  la fenêtre, ou choisit, le fichier d'empreintes (CSV) récupéré dans son espace client, ou le fichier des
  attestations (JSON). Le CSV porte désormais, en fin de ligne, le lien et la signature du groupe (`link_id`,
  `attestation`) : il se vérifie tel quel. Le résultat nomme le fichier contrôlé ; le procès-verbal donne son
  nom et son empreinte SHA-256. En ligne de commande, `--attestations` accepte les deux formes, et la recherche
  à côté de l'archive demeure.
- **Confirmation par SMS** : le résultat et le procès-verbal comptent les codes de confirmation demandés, remis
  à l'opérateur, saisis et reconnus, refusés, et les envois échoués, d'après le journal des lectures.

- **Liens renouvelés** : l'ordre de chaque renouvellement (`mailstone-notify/secret-renewal/v1`, ligne `renewal` de
  `codes.csv`) est recalculé et retrouvé dans son arbre ; il doit désigner un lien déposé pour le message qu'il
  nomme, puis la feuille de dépôt du nouveau lien, et les renouvellements d'une même ligne doivent se suivre. Le
  message qui porte le nouveau lien est prouvé par `preuve-renouvellements.csv`, vérifié comme `preuve.csv`
  (feuilles, arbres, message reconstitué). Les lignes de `resultat.csv` restent celles du fichier d'entrée.
- **Preuve de lecture par destinataire** : la vérification d'une ligne d'une campagne de codes ou de documents
  confidentiels (onglet « Destinataires », commande `line`) porte désormais aussi sur son lien. Elle dit si le
  contenu a été remis au destinataire et quand, combien de tentatives ont été refusées, si le lien a été révoqué
  ou renouvelé, puis vérifie un à un, dans l'ordre du temps, le dépôt, chaque événement du journal des lectures
  (feuille recalculée, place dans son arbre, jeton, empreinte et signature Ed25519 de l'événement), l'ordre de
  chaque renouvellement, le message et le dépôt du nouveau lien. Le document de preuve de la ligne s'intitule alors
  « Preuve d'envoi, d'acheminement et de lecture » et porte ce compte rendu ; le dossier technique donne chaque
  feuille et l'événement du journal qui la fonde. Le message qui a porté un nouveau lien est reconstitué et comparé
  à son empreinte, comme celui de la ligne. Dans la recherche d'un destinataire, le statut dit aussi « lu » ou
  « non lu ». Le résultat de la vérification d'une archive compte, par destinataire, ceux qui ont lu leur lien et
  ceux qui ne l'ont pas lu, les tentatives refusées, les liens renouvelés et révoqués : tuiles sous « Résultat par
  destinataire », ligne du résumé et ligne du procès-verbal. Une ligne d'une campagne sans codes se vérifie comme avant.
- **Attestations de MOA Network** : pour un code créé par le réseau à l'ouverture du lien, la feuille de dépôt porte
  désormais l'identité que le réseau signe (`identity`) et `codes.json` la clé publique du groupe (`moa_group_key`).
  Quand l'émetteur fournit le fichier des attestations qu'il enregistre depuis son espace client
  (`mailstone-notify/fingerprint-attestations/v1`, placé dans le dossier, à côté de l'archive, ou désigné par
  `--attestations`), l'outil vérifie pour chaque empreinte de vérification la signature du groupe (BLS12-381), que
  l'identité est celle du dépôt du lien, donc d'un lien déposé et horodaté avant son ouverture, et que le journal
  des lectures porte bien le dépôt d'une empreinte pour ce lien. Aucune clé n'est nécessaire. Une empreinte modifiée,
  attribuée à un autre lien ou signée pour une autre identité fait échouer la vérification. Un fichier partiel est
  accepté : le résumé compte les empreintes déposées qu'il ne couvre pas. Sans fichier, le résumé dit que les
  attestations n'ont pas été contrôlées.
- **Clé du groupe reconnue par l'outil** : la clé qui signe les attestations (`moa_group_key`) doit être celle d'un
  groupe de MOA Network intégré à l'outil. Une archive dont les codes sont signés par un autre groupe est déclarée
  non conforme, même si chaque signature est valide : rien ne montre que le réseau a créé ces codes. Pour un groupe
  d'essai, `--moa-group-keys fichier` (ou le réglage « Clés de groupe supplémentaires » de l'application) ajoute
  des clés, une par ligne en hexadécimal, suivie d'un nom si l'on veut ; le résumé, l'application et le
  procès-verbal disent alors que la clé a été ajoutée par l'opérateur et donnent son empreinte SHA-256.
- **Autorité d'horodatage non reconnue** : quand la signature d'un jeton est valide mais que son signataire ne
  relève pas d'une autorité reconnue par l'outil, le résumé, l'application et le procès-verbal le disent et nomment
  le signataire, au lieu de compter le jeton parmi les jetons invalides sans autre précision. L'application explique
  au-dessus des écarts ce que cela signifie et où ajouter le certificat d'une autorité d'essai.
- **Journal de campagne** : chaque événement de `journal-campagne.csv` (`mailstone-notify/campaign-event/v1`) est
  recalculé et retrouvé dans son arbre ; les événements doivent se chaîner, numérotés sans trou, chacun portant la
  feuille du précédent. Un événement retiré, ajouté, déplacé ou modifié fait échouer la vérification. Une campagne
  sans code ni document confidentiel a désormais son journal elle aussi : ses événements sont dans des arbres
  d'étape `journal`, vérifiés de la même façon, et le résumé comme le procès-verbal en donnent le compte. Une archive
  qui porte un tel journal ne se vérifie qu'à partir de cette version.

### Modifié

- **Procès-verbal, tableau des résultats** : les contrôles sont rangés par famille (messages et destinataires,
  codes confidentiels, MOA Network, scellement et horodatage), chacun avec une marque (vérifié, en échec, non
  contrôlé), un nom court, sa méthode en petit et ses détails sur toute la largeur. Les chiffres sont inchangés.
- **Clé de groupe non reconnue** : l'écart est porté par la seule ligne « Groupe qui a créé les codes » ; la
  ligne des codes confidentiels reste conforme quand dépôts, lectures et journal se vérifient.
- **Archive sans ancrage Stellar** : le résultat dit qu'aucune transaction n'est portée par l'archive, au lieu
  de « 0 transactions confirmées ».

### Sécurité

- Dépendances montées pour solder les avis de sécurité ouverts sur le dépôt : Wails 2.13.0 (et, par lui, Echo
  4.16.3) dans l'application ; Wails 2.13.0, go-git 5.19.2, go-billy 5.9.0, circl 1.6.3 et `golang.org/x/image`
  0.41.0 dans l'outil de construction (`ci/wails-cli`). Aucun de ces avis ne touchait les fichiers publiés : Echo
  n'est compilé que dans le mode développement de Wails, les autres modules ne servent qu'à la CLI de
  construction, et l'application ne règle pas `BindingsAllowedOrigins`.

## [1.1.0] — 2026-11-30

### Ajouté

- **Feuille d'ouverture de version 2** (`mailstone-notify/open/v2`) : les champs de la version 1, puis
  `original_sha256`, l'empreinte du fichier d'origine remis par le client avant sa mise en forme pour la campagne.
  La commande, l'application et le procès-verbal la relèvent ; elle se compare au `sha256sum` du fichier du client,
  qui n'est pas dans l'archive. Les dossiers de preuve en version 1 se vérifient comme avant.
- **Fichiers Windows signés** : les exécutables et l'installateur `.msi` portent la signature de code de MailStone,
  horodatée ; l'installateur est construit à partir de l'application signée. Windows 11 (Contrôle intelligent des
  applications) ne les refuse plus. La release sort du workflow en brouillon et `scripts/signer-windows.sh` la
  termine depuis le poste du titulaire du certificat (`docs/signature-windows.md`).

### Durci

- `opening.json` et `closing.json` : le préfixe doit être un format publié et la liste des champs celle de ce
  format, dans son ordre. Un enregistrement qui en déclare d'autres est non conforme (auparavant, la feuille était
  recalculée avec les champs déclarés, sans les confronter au format).

## [1.0.2] — 2026-11-29

### Corrigé

- **Release** : le fichier `SHA256SUMS` de la 1.0.1 se listait lui-même avec l'empreinte d'un fichier vide (le `ls` du
  workflow voyait le fichier en cours d'écriture) ; `sha256sum -c SHA256SUMS` échouait donc sur la release entière.
  Le workflow exclut le fichier par son nom et se contrôle lui-même avant de publier. Aucun changement dans
  l'application ni dans la commande ; les exécutables de la 1.0.1 étaient corrects.

## [1.0.1] — 2026-11-29

### Corrigé

- **Installeur Windows** : les textes de l'assistant étaient coupés par des points de suspension (une ligne par
  contrôle, phrases trop longues) ; phrases raccourcies et contrôles sur deux lignes là où il le faut. Aucun
  changement dans l'application ni dans la commande.

## [1.0.0] — 2026-11-28

Première version publiée de l'application de bureau, après recette sur les cinq dossiers de preuve réels d'une campagne
de novembre 2026 (7 182 destinataires), et reprise de la commande dans ce dépôt.

### Ajouté

- **MailStone Notify Verify**, application de bureau (`msn-verify-desktop`, Windows, Linux et macOS) : on dépose
  l'archive de preuve ou la synthèse, on vérifie, on lit le verdict en langage courant, on enregistre le procès-verbal ;
  recherche d'un destinataire sur les colonnes du fichier de résultat et document de preuve de la ligne, message exact ;
  chronologie certifiée par les jetons d'horodatage ; journal des vérifications exportable ; comparaison de l'empreinte de
  l'archive reçue ; interrupteur « Mode avancé » (empreintes, arbres, jetons, compte rendu, commande équivalente) ;
  interface en français et en anglais ; hors ligne sauf Stellar sur demande.
- **Trois contrôles de plus**, dans la commande comme dans l'application : le **fichier de résultat** lu par le client est
  confronté aux faits prouvés (statut et date de chaque ligne, aucune ligne manquante d'un côté ni de l'autre, nombre
  de lignes annoncé par la feuille d'ouverture) ; l'**ordre des horodatages** suit celui des arbres (ouverture, séquences
  de chaque étape, clôture) ; les lignes **corrigées** par un événement postérieur sont comptées. Le procès-verbal les
  consigne, ainsi que l'**empreinte SHA-256 de l'exécutable** qui a vérifié, et dit que le certificat de cachet n'est pas
  vérifié jusqu'à une autorité. « À propos » liste ce que l'outil ne vérifie pas.
- **Arbre d'un fait dessiné** dans la fiche du destinataire (« Voir l'arbre de ce fait ») : le chemin de la feuille à la
  racine horodatée, les voisins et les sous-arbres repliés avec leur nombre de feuilles, en mots simples ; les empreintes
  intermédiaires (`nodes`) sont aussi dans le dossier technique JSON.
- **Impression** du verdict de la campagne et de la fiche d'un destinataire (bouton « Imprimer », Ctrl P) : l'écran tel
  qu'affiché sous un en-tête qui nomme le dossier et l'empreinte de l'archive, avec la mention que le procès-verbal
  PDF fait foi.
- **Calcul d'empreinte** (bouton sur la ligne des onglets) : une petite fenêtre qui calcule le SHA-256 de n'importe quel
  fichier, choisi ou déposé, ou d'un texte collé (le texte exact d'une feuille, copié du dossier technique, redonne
  l'empreinte de la feuille), le compare à une empreinte attendue et garde la liste des calculs ; pour contrôler sans
  quitter l'application les empreintes qu'elle affiche ou qu'un courriel annonce.
- Le bouton « Vérifier les jetons de l'archive » est grisé tant qu'aucune archive de preuve n'est ouverte.
- L'archive zip est acceptée telle quelle (`<dir|zip>`) et **lue en place, sans extraction** sur le disque, par la
  commande comme par l'application ; l'empreinte SHA-256 de l'archive est consignée dans les documents. La commande
  vérifie aussi ce que la synthèse prouve seule (cachet du rapport et fichiers nommés).
- **Dossier technique du destinataire** (mode avancé) : pour chaque feuille de la ligne, ouverture comprise, le texte
  exact haché, l'empreinte recalculée, l'arbre, l'index, le chemin d'audit, la racine, la feuille de lien, le jeton
  RFC 3161 en base64 avec ses contrôles, la transaction Stellar ; JSON à copier ou enregistrer ; bloc « Copier pour
  MailStone Verifier » au format de l'onglet Merkle de l'outil open source.
- **Export des arbres de la campagne** (JSON) : chaque arbre avec ses feuilles dans l'ordre et, pour chacune, le
  destinataire et le fait dont elle vient, sa racine recalculée, son jeton en base64 et sa transaction ; les feuilles
  d'ouverture et de clôture en clair ; les empreintes des fichiers livrés, pour savoir quel `preuve.csv` va avec.
- Bouton vers le guide technique écrit dans l'archive ; panneau « Formats de la preuve » dans À propos.
- **Résultat par destinataire** après la vérification : destinataires, acheminés, non remis, par statut (par domaine en mode
  avancé), et **export des non remis** au format du fichier de résultat, colonnes du client puis les nôtres : la liste des
  destinataires à joindre autrement.
- **Message tel qu'envoyé** dans la fiche d'un destinataire : en-têtes et texte du message reconstitué, jamais de rendu
  HTML ; pièces jointes listées et enregistrables sous leur nom d'origine, empreinte vérifiée.
- **Jetons d'horodatage de l'archive** (mode avancé) : un clic liste et vérifie chaque jeton du dossier `tsa/` contre la
  racine de son arbre : autorité, date, série, couverture de la racine, signature, chaîne de confiance, empreinte
  conforme à `trees.csv` ; les jetons qu'aucun arbre ne nomme sont listés à part. Un `.tsr` reçu par ailleurs se
  vérifie aussi, avec une empreinte attendue, comme dans MailStone Verifier.
- **Dossier de preuve synthétique pour les tests** (`internal/testbundle`) : lignes `example.test`, messages avec et
  sans pièce jointe, correction, arbres chaînés, enregistrements d'ouverture et de clôture, rapport, jetons RFC 3161
  d'une autorité de test créée avec le dossier et reconnue par le processus de test seulement. La suite de tests
  rejoue la chaîne complète (conforme, cinq altérations refusées, archive zip, commande) sans donnée réelle ni réseau.
- Recherche d'un destinataire : la colonne « Trouvé dans » dit où le texte cherché a été trouvé, surligné.
- Moteur commun `internal/verify`, partagé par la commande et l'application.
- **Installeurs** : paquet Debian/Ubuntu `.deb` (application et commande, menu des applications, « Ouvrir avec » des
  archives zip, dépendances déclarées), installeur Windows `.msi` (par machine, menu Démarrer, assistant en français,
  construit sous Linux avec wixl), image disque macOS `.dmg` (exécutable universel, signature ad hoc) ; `make build-all`.
- **Release GitHub Actions** (`release.yml`) sur chaque étiquette `v*` : construction sur Ubuntu 22.04 et macOS 15,
  mentions des tiers vérifiées, `SHA256SUMS` sur l'ensemble, notes tirées de ce journal ; `ci.yml` (version, mentions,
  vet, tests) à chaque poussée ; actions épinglées par commit.
- **Mentions des tiers** étendues à l'application de bureau (Wails, go-webview2 et leurs dépendances) et aux composants
  du système appelés sans être distribués (WebKitGTK, WebView2, WebKit).
- `SECURITY.md` : comment signaler une faiblesse, périmètre, versions corrigées.

### Modifié

- Code importé du dépôt interne (`apps/notify-verify`), module `github.com/mailstone/mailstone-notify-verify`,
  licence MIT.
