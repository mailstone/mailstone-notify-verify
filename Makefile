.PHONY: help tools dev build-linux build-windows build-darwin desktop cli deb msi dmg build-all checksums test vet check-version mentions-tiers clean

# The version is written in one place, info.productVersion of wails.json:
# the desktop binaries embed it (About box) and Wails stamps it in the
# Windows executable; the command receives it by -ldflags. check-version
# holds the CHANGELOG and the git tag to it.
#
# The Wails CLI is built from ci/wails-cli (see its README): the published
# CLI breaks with recent Go toolchains. WAILS=... overrides it. The front end
# is plain JavaScript on window.go: no generated bindings (-skipbindings), so
# a cross build needs no host toolchain beyond Go.
#
# Release: .github/workflows/release.yml runs build-linux, cli and deb on
# Ubuntu 22.04, build-windows and msi on Ubuntu 22.04 (msitools), build-darwin
# and dmg on macOS, then publishes dist/ with SHA256SUMS.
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
	$(WAILS) build -platform linux/amd64 -tags webkit2_41 -trimpath -skipbindings -o $(LINUX_BIN)
	mkdir -p $(DIST) && cp build/bin/$(LINUX_BIN) $(DIST)/

build-windows: $(WAILS) ## Application de bureau Windows amd64, compilée depuis Linux
	$(WAILS) build -platform windows/amd64 -trimpath -skipbindings -o $(WINDOWS_BIN)
	mkdir -p $(DIST) && cp build/bin/$(WINDOWS_BIN) $(DIST)/

build-darwin: $(WAILS) ## Application macOS universelle build/bin/mailstone-notify-verify.app (sur un Mac avec Xcode)
	$(WAILS) build -platform darwin/universal -trimpath -skipbindings

desktop: build-linux build-windows ## Les deux applications de bureau

deb: ## Paquet Debian/Ubuntu dist/mailstone-notify-verify_<version>_amd64.deb (binaire Linux requis ; la commande si dist/msn-verify-linux-amd64 existe)
	scripts/build-deb.sh build/bin/$(LINUX_BIN) $(DIST)/msn-verify-linux-amd64

msi: ## Installateur Windows dist/mailstone-notify-verify-<version>-x64.msi (binaire Windows requis ; wixl et msitools)
	scripts/build-msi.sh build/bin/$(WINDOWS_BIN)

dmg: ## Image disque macOS dist/mailstone-notify-verify-<version>-macos.dmg (sur un Mac, après build-darwin)
	scripts/build-dmg.sh

build-all: build-linux build-windows cli deb msi checksums ## Tout ce qu'une release publie, sauf macOS : binaires, commande, .deb, .msi, SHA256SUMS

cli: ## La commande msn-verify pour les cinq cibles, dans dist/
	mkdir -p $(DIST)
	for t in $(CLI_TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; ext=""; [ "$$os" = windows ] && ext=.exe; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags="-w -s -X main.version=$(VERSION)" -o $(DIST)/msn-verify-$$os-$$arch$$ext ./cmd/msn-verify || exit 1; \
	done

checksums: ## Mentions des tiers copiées dans dist/, puis empreintes SHA-256 de tout ce que dist/ contient
	mkdir -p $(DIST) && cp THIRD-PARTY-NOTICES.md $(DIST)/
	cd $(DIST) && ls | grep -v -x SHA256SUMS | LC_ALL=C sort | xargs sha256sum > SHA256SUMS && cat SHA256SUMS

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
