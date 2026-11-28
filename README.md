# msn-verify

Verifies a MailStone Notify deliverable without MailStone. Independent code on purpose: it re-implements the published message, leaf and tree formats from their description and shares nothing with `msn`.

```
msn-verify bundle <dir|zip> [--messages DIR] [--stellar] [--horizon URL] [--out proces-verbal.pdf] [--workdir DIR]
msn-verify line <dir|zip> <ms_id> [--messages DIR] [--eml message.eml] [--stellar] [--horizon URL] [--out proof.pdf] [--workdir DIR]
msn-verify version
```

`<dir|zip>` is the proof archive (`<campaign>-preuve.zip`), given as the archive itself or as the folder it was unzipped into. An archive is unzipped first, into a folder of the same name next to it (or in `--workdir`); an entry that would land outside that folder, a symbolic link, or an archive whose announced size exceeds the cap is refused. Given the summary handed to the decision maker (`<campaign>-synthese.zip`), `bundle` checks what the summary can prove on its own, the electronic seal of `rapport.pdf` and the files it names, and says that the proof itself needs the proof archive. It holds the bundle and the messages (`messages/`, `pieces/`, `recu/`); `--messages DIR` reads them from elsewhere. With them, the customer redoes the proof from the message itself: every message is rebuilt (attachment bodies put back from `pieces/`, base64 on 76 columns, CRLF), its SHA-256 compared with `message_hash`, its recipient, identifiers and attachments with the row; `recu/` and `pieces.csv` are compared with the opening leaf. Without them (a bundle delivered before the messages were), `message_hash` is taken as the proof file states it, and the output says so.

Every run writes a PDF in the current directory, `msn-verify-<id>-<date>.pdf` unless `--out` names it: the procès-verbal of a bundle (verdict, execution facts, per-tree results, SHA-256 of every file of the directory) or the proof document of a line. Without `--horizon`, the network named in `trees.csv` picks the Horizon server (public or testnet).

`bundle` recomputes every leaf of `preuve.csv`, rebuilds every tree of `trees.csv` (with the link leaf at index 0 and the chain to the previous token), opens every `.tsr` (CMS signature, RSASSA-PSS included; timeStamping EKU; messageImprint = root), checks `opening.json` and `closing.json` (including the hashes of the delivered files), and with `--stellar` confirms each transaction's memo on Horizon. Exit code 0 when everything is consistent, 1 otherwise.

`line` does the same for one recipient and writes its proof document (message, facts, leaves, Merkle paths, tokens, transactions, execution facts) and, when the messages are at hand, the exact message (`msn-verify-<ms_id>-<date>.eml`, or `--eml`). A rebuilt message that does not match `message_hash` is never written out.

The technical guide to redo all of this by hand, with a one-page reference script, is `apps/notify/internal/export/GUIDE-TECHNIQUE.md`; it is written into every proof archive.

The verification itself lives in `internal/verify`, shared by this command and the desktop application (`cmd/msn-verify-desktop`, in preparation): opening a folder or an archive, verifying a bundle, a summary or one line, searching the lines, preparing the documents. The command only parses its arguments and prints.

Build: `go build -ldflags "-X main.version=<tag>" ./cmd/msn-verify`.

## Third-party notices

`THIRD-PARTY-NOTICES.md` lists the Go modules compiled into the released binaries, with the text of their licences, and is
shipped with the binaries. After a dependency change, run `scripts/mentions-tiers.sh` and commit the file; the release build runs `scripts/mentions-tiers.sh --verifier` and fails when it is out of date.
