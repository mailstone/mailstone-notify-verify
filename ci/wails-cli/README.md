# CLI Wails

Module à part qui construit la CLI Wails à la version du `go.mod` de l'application (v2.10.2), avec un
`golang.org/x/tools` récent : la CLI publiée embarque x/tools v0.30, dont l'analyse des paquets échoue avec les
chaînes Go récentes (`internal error: package "bufio" without types`). `make tools` la construit dans `.tools/wails`.

Lors d'une montée de version de Wails, aligner la version ici et dans le `go.mod` de l'application.
