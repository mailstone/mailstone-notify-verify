.PHONY: help tools dev build-linux build-windows build-darwin desktop cli checksums test vet check-version mentions-tiers clean

# The version is written in one place, info.productVersion of wails.json:
# the desktop binaries embed it (About box) and Wails stamps it in the
# Windows executable; the command receives it by -ldflags. check-version
# holds the CHANGELOG and the git tag to it.
#
# The Wails CLI is built from ci/wails-cli (see its README): the published
# CLI breaks with recent Go toolchains. WAILS=... overrides it.
TOOLS := $(CURDIR)/.tools
WAILS ?= $(TOOLS)/wails
VERSION := $(shell sed -n 's/.*"productVersion": "\(.*\)".*/\1/p' wails.json)
DIST := dist
LINUX_BIN := msn-verify-desktop-linux-amd64
WINDOWS_BIN := msn-verify-desktop-windows-amd64.exe
CLI_TARGETS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

help: ## Liste des cibles
	@echo "MailStone Notify Verify $(VERSION) - Makefile"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'

tools: $(TOOLS)/wails ## Construit la CLI Wails dans .tools/

$(TOOLS)/wails: ci/wails-cli/go.mod ci/wails-cli/go.sum
	cd ci/wails-cli && go build -o $(TOOLS)/wails github.com/wailsapp/wails/v2/cmd/wails

dev: $(WAILS) ## Lance l'application de bureau en mode développement
	$(WAILS) dev -tags webkit2_41

build-linux: $(WAILS) ## Application de bureau Linux amd64 (WebKitGTK 4.1, en-têtes GTK requis)
	$(WAILS) build -platform linux/amd64 -tags webkit2_41 -trimpath -o $(LINUX_BIN)
	mkdir -p $(DIST) && cp build/bin/$(LINUX_BIN) $(DIST)/

build-windows: $(WAILS) ## Application de bureau Windows amd64, compilée depuis Linux
	$(WAILS) build -platform windows/amd64 -trimpath -o $(WINDOWS_BIN)
	mkdir -p $(DIST) && cp build/bin/$(WINDOWS_BIN) $(DIST)/

build-darwin: $(WAILS) ## Application macOS universelle (sur un Mac avec Xcode)
	$(WAILS) build -platform darwin/universal -trimpath

desktop: build-linux build-windows ## Les deux applications de bureau

cli: ## La commande msn-verify pour les cinq cibles, dans dist/
	mkdir -p $(DIST)
	for t in $(CLI_TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; ext=""; [ "$$os" = windows ] && ext=.exe; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="-w -s -X main.version=$(VERSION)" -o $(DIST)/msn-verify-$$os-$$arch$$ext ./cmd/msn-verify || exit 1; \
	done

checksums: ## Empreintes SHA-256 de tout ce que dist/ contient
	cd $(DIST) && ls | grep -v SHA256SUMS | xargs sha256sum > SHA256SUMS && cat SHA256SUMS

check-version: ## Vérifie que CHANGELOG et tag git portent la version de wails.json
	@test -n "$(VERSION)" || { echo "productVersion absent de wails.json"; exit 1; }
	@grep -q '^## \[$(VERSION)\]' CHANGELOG.md || { echo "CHANGELOG.md : pas d'entrée [$(VERSION)]"; exit 1; }
	@tag=$$(git describe --exact-match --tags HEAD 2>/dev/null || true); \
	if [ -n "$$tag" ] && [ "$$tag" != "v$(VERSION)" ]; then echo "tag $$tag ≠ v$(VERSION) (wails.json)"; exit 1; fi
	@echo "version $(VERSION) cohérente"

mentions-tiers: ## Régénère THIRD-PARTY-NOTICES.md ; VERIFIER=1 vérifie seulement
	scripts/mentions-tiers.sh $(if $(VERIFIER),--verifier)

test: ## Tests Go du moteur et de la commande (aucun accès réseau)
	go test -count=1 ./internal/... ./cmd/...

vet: ## go vet : moteur et commande, application de bureau pour Linux et Windows
	go vet ./internal/... ./cmd/...
	go vet -tags webkit2_41 .
	GOOS=windows go vet .

clean: ## Supprime les binaires et les outils construits (build/bin, dist, .tools, .cache)
	rm -rf ./build/bin ./dist ./.tools ./.cache

.DEFAULT_GOAL := help
