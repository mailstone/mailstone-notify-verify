# Sécurité · Security

## Signaler une faiblesse

Si vous découvrez une faiblesse de MailStone Notify Verify (un dossier de preuve altéré que l'outil déclare conforme, une
entrée construite qui le fait planter ou exécuter du code, une dépendance vulnérable, un doute sur l'intégrité des
exécutables publiés), **n'ouvrez pas de ticket public**. Deux canaux :

- le **signalement privé de GitHub** : onglet « Security » du dépôt, « Report a vulnerability » ; le rapport n'est visible
  que des mainteneurs ;
- le courriel à **contact@mailstone.fr**.

Décrivez le problème, la façon de le reproduire, la version et le système concernés, et si vous souhaitez être cité quand
la correction sera publiée. Nous accusons réception sous cinq jours ouvrés et vous tenons informé jusqu'à la publication.

Périmètre : le code de ce dépôt (la commande `msn-verify` et l'application de bureau `msn-verify-desktop`). L'outil
travaille hors ligne, n'envoie rien et ne demande aucun identifiant ; le seul accès réseau possible, la consultation de la
blockchain Stellar, n'a lieu que sur demande. Hors périmètre : le service MailStone Notify lui-même, les autorités
d'horodatage, les explorateurs Stellar et le composant web du système (WebKitGTK, WebView2, WebKit).

Seule la dernière version publiée reçoit des correctifs : mettez à jour avant de signaler. Vérifiez toujours l'empreinte
d'un exécutable téléchargé avec le fichier `SHA256SUMS` de la release ; l'écran « À propos » affiche celle de
l'exécutable en cours.

## Reporting a weakness

If you find a weakness in MailStone Notify Verify (a tampered proof bundle the tool declares compliant, a crafted input
that crashes it or runs code, a vulnerable dependency, a doubt about the integrity of the published binaries), **do not
open a public issue**. Two channels:

- **GitHub private vulnerability reporting**: the repository's "Security" tab, "Report a vulnerability"; the report is
  visible to the maintainers only;
- e-mail to **contact@mailstone.fr**.

Describe the problem, how to reproduce it, the version and the system, and whether you wish to be credited when the fix
ships. We acknowledge within five working days and keep you informed until the fix is published.

Scope: the code of this repository (the `msn-verify` command and the `msn-verify-desktop` desktop application). The tool
works offline, sends nothing and needs no credentials; its only possible network access, reading the Stellar blockchain,
happens on request only. Out of scope: the MailStone Notify service itself, the timestamping authorities, the Stellar
explorers and the web component of the system (WebKitGTK, WebView2, WebKit).

Only the latest published version receives fixes: update before reporting. Always check a downloaded executable against
the `SHA256SUMS` file of the release; the "About" screen shows the digest of the running executable.
