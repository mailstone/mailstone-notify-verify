# Journal des modifications

Format inspiré de [Keep a Changelog](https://keepachangelog.com/fr/1.1.0/) ; numérotation [SemVer](https://semver.org/lang/fr/).

## [0.1.0] — 2026-11-28

Première version de recette de l'application de bureau, et reprise de la commande dans ce dépôt.

### Ajouté

- **MailStone Notify Verify**, application de bureau (`msn-verify-desktop`, Windows et Linux ; macOS à suivre) : on dépose
  l'archive de preuve ou la synthèse, on vérifie, on lit le verdict en langage courant, on enregistre le procès-verbal ;
  recherche d'un destinataire sur les colonnes du fichier de résultat et document de preuve de la ligne, message exact ;
  chronologie certifiée par les jetons d'horodatage ; journal des vérifications exportable ; comparaison de l'empreinte de
  l'archive reçue ; interrupteur « Mode avancé » (empreintes, arbres, jetons, compte rendu, commande équivalente) ;
  interface en français et en anglais ; hors ligne sauf Stellar sur demande.
- `msn-verify` accepte l'archive zip elle-même (`<dir|zip>`, option `--workdir`) et vérifie ce que la synthèse prouve
  seule (cachet du rapport et fichiers nommés).
- **Dossier technique du destinataire** (mode avancé) : pour chaque feuille de la ligne, ouverture comprise, le texte
  exact haché, l'empreinte recalculée, l'arbre, l'index, le chemin d'audit, la racine, la feuille de lien, le jeton
  RFC 3161 en base64 avec ses contrôles, la transaction Stellar ; JSON à copier ou enregistrer ; bloc « Copier pour
  MailStone Verifier » au format de l'onglet Merkle de l'outil open source.
- **Export des arbres de la campagne** (JSON) : chaque arbre avec ses feuilles dans l'ordre, sa racine recalculée, son
  jeton et sa transaction.
- Bouton vers le guide technique écrit dans l'archive ; panneau « Formats de la preuve » dans À propos.
- **Résultat par destinataire** après la vérification : destinataires, acheminés, non remis, par statut (par domaine en mode
  avancé), et **export des non remis** au format du fichier de résultat, colonnes du client puis les nôtres : la liste des
  destinataires à joindre autrement.
- **Comparer avec votre fichier d'origine** : la copie gardée par le client est comparée à l'empreinte scellée avant le
  premier envoi ; le fichier scellé est nommé quand elle diffère (adresses corrigées avant l'envoi).
- **Message tel qu'envoyé** dans la fiche d'un destinataire : en-têtes et texte du message reconstitué, jamais de rendu
  HTML ; pièces jointes listées et enregistrables sous leur nom d'origine, empreinte vérifiée.
- **Vérifier un jeton d'horodatage** (mode avancé) : un fichier `.tsr` au choix, autorité, date, empreinte couverte,
  signature, chaîne de confiance, et couverture d'une empreinte attendue, comme dans MailStone Verifier.
- **Dossier de preuve synthétique pour les tests** (`internal/testbundle`) : lignes `example.test`, messages avec et
  sans pièce jointe, correction, arbres chaînés, enregistrements d'ouverture et de clôture, rapport, jetons RFC 3161
  d'une autorité de test créée avec le dossier et reconnue par le processus de test seulement. La suite de tests
  rejoue la chaîne complète (conforme, cinq altérations refusées, archive zip, commande) sans donnée réelle ni réseau.
- Recherche d'un destinataire : la colonne « Trouvé dans » dit où le texte cherché a été trouvé, surligné.
- Moteur commun `internal/verify`, partagé par la commande et l'application.

### Modifié

- Code importé du dépôt interne (`apps/notify-verify`), module `github.com/mailstone/mailstone-notify-verify`,
  licence MIT.
