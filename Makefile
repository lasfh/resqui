BIN       := bin/resqui
WEB       := web
DIST      := internal/infrastructure/assets/dist
VSCODE    := vscode
ADDR      ?= 127.0.0.1:7378

# VERSION alimenta -ldflags (-X main.version, validado em TestSetVersionSetsUserAgent) e o Info.plist.
VERSION   ?= 0.0.0
LDFLAGS   := -X main.version=$(VERSION)
RELEASE_LDFLAGS := -s -w $(LDFLAGS)
# No go test o pacote main usa o caminho de importação completo em vez de "main".
TEST_LDFLAGS := -X github.com/lasfh/resqui/cmd/resqui.version=$(VERSION)

GO_DIRS   := cmd internal

.PHONY: help
help: ## Lista os alvos disponíveis
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

.PHONY: deps
deps: ## Baixa as dependências de Go, do frontend e da extensão do VS Code
	go mod download
	cd $(WEB) && npm install
	cd $(VSCODE) && npm install

.PHONY: web
web: ## Compila o frontend para dentro do pacote de assets
	cd $(WEB) && npm run build
	@touch $(DIST)/.gitkeep

# Fora do check porque sobe contêineres locais e leva minutos; imagens são descartáveis (dev.resqui.teste=1).
.PHONY: servicos-teste
servicos-teste: ## Testes dos serviços em contêiner com o Docker desta máquina (sobe contêineres)
	RESQUI_TESTE_SERVICOS=1 go test -race -count=1 -ldflags '$(TEST_LDFLAGS)' \
		./internal/adapter/outbound/oci/... ./internal/adapter/outbound/containerservice/... ./cmd/resqui/...

.PHONY: build
build: web ## Gera o binário único com a interface embutida
	@mkdir -p bin
	go build -ldflags '$(LDFLAGS)' -o $(BIN) ./cmd/resqui
	@echo "pronto: $(BIN)"

APP := bin/Resqui.app

.PHONY: app
app: build ## Empacota o Resqui.app do macOS (indicador na barra de menu)
	@rm -rf $(APP)
	@mkdir -p $(APP)/Contents/MacOS $(APP)/Contents/Resources
	@cp packaging/Info.plist $(APP)/Contents/Info.plist
	@plutil -replace CFBundleShortVersionString -string '$(VERSION)' $(APP)/Contents/Info.plist
	@plutil -replace CFBundleVersion -string '$(VERSION)' $(APP)/Contents/Info.plist
	@cp packaging/AppIcon.icns $(APP)/Contents/Resources/AppIcon.icns
	@cp $(BIN) $(APP)/Contents/MacOS/resqui
	@# Assinatura ad-hoc evita avisos do macOS a cada recompilação local.
	@codesign --force --deep --sign - $(APP) 2>/dev/null || true
	@echo "pronto: $(APP)  (arraste para /Applications)"

.PHONY: install
install: app ## Copia o Resqui.app para /Applications
	@rm -rf /Applications/Resqui.app /Applications/resqui.app
	@cp -R $(APP) /Applications/Resqui.app
	@echo "instalado em /Applications/Resqui.app"

.PHONY: dmg
dmg: web ## Gera .dmg e .app.zip do macOS em dist/
	@mkdir -p bin dist
	go build -trimpath -ldflags '$(RELEASE_LDFLAGS)' -o $(BIN) ./cmd/resqui
	./packaging/scripts/package-macos.sh $(BIN) $(shell go env GOARCH) $(VERSION) dist

.PHONY: run
run: build ## Compila tudo e sobe o servidor
	$(BIN) -addr $(ADDR)

.PHONY: dev-api
dev-api: ## Sobe só a API, para desenvolvimento (porta 7378)
	go run ./cmd/resqui -v -dev

.PHONY: dev-web
dev-web: ## Sobe o Vite com proxy para a API local (porta 5173)
	cd $(WEB) && npm run dev

.PHONY: test
test: ## Roda os testes de Go
	go test -ldflags '$(TEST_LDFLAGS)' ./...

.PHONY: fmt-check
fmt-check: ## Falha se algum arquivo Go não estiver formatado
	@nao=$$(gofmt -l $(GO_DIRS)); \
		if [ -n "$$nao" ]; then echo "sem gofmt:"; echo "$$nao"; exit 1; fi

.PHONY: i18n-check
i18n-check: ## Idiomas: texto solto na interface e cobertura do catálogo do servidor
	cd $(WEB) && npm run --silent i18n:check
	go test ./internal/domain/i18n -run TestCoverage

# Espelha o CI. O vet com GOOS trocado verifica arquivos com build tags de Windows e Linux.
.PHONY: check
check: fmt-check ## gofmt, vet (também para Linux e Windows), testes com -race, textos e testes, tipos e lint do frontend, extensão do VS Code
	go vet ./...
	GOOS=windows go vet ./...
	GOOS=linux go vet ./...
	go test -race -ldflags '$(TEST_LDFLAGS)' ./...
	cd $(WEB) && npm run --silent i18n:check
	cd $(WEB) && npm test
	cd $(WEB) && npx tsc -b
	cd $(WEB) && npm run lint
	$(MAKE) --no-print-directory vscode-check

# A extensão procura o binário em vscode/bin/ (ignorado pelo git e embutido no .vsix).
VSCODE_RESQUI := $(VSCODE)/bin/resqui$(shell go env GOEXE)

.PHONY: vscode
vscode: web ## Prepara a extensão do VS Code: binário em vscode/bin, dependências e compilação
	@mkdir -p $(VSCODE)/bin
	go build -ldflags '$(LDFLAGS)' -o $(VSCODE_RESQUI) ./cmd/resqui
	cd $(VSCODE) && npm install
	cd $(VSCODE) && npm run compile
	@echo "pronto: abra $(VSCODE)/ no VS Code e aperte F5, ou rode code --extensionDevelopmentPath=$(CURDIR)/$(VSCODE)"

.PHONY: vscode-check
vscode-check: ## Extensão do VS Code: tipos, testes de unidade e paridade dos textos
	cd $(VSCODE) && npx tsc -p . --noEmit
	cd $(VSCODE) && npm test

# Fora do check porque abre janela do VS Code; usa o binário real em vscode/bin.
.PHONY: vscode-integracao
vscode-integracao: vscode ## Teste da extensão dentro de um VS Code de verdade, com o binário real (abre uma janela)
	cd $(VSCODE) && RESQUI_BIN=$(CURDIR)/$(VSCODE_RESQUI) node scripts/integracao.mjs

# Versão do vsce fixada para builds reproduzíveis do .vsix.
VSCODE_ALVO := $(subst windows,win32,$(shell go env GOOS))-$(subst amd64,x64,$(shell go env GOARCH))
VSCE := @vscode/vsce@4.1.1

.PHONY: vscode-pacote
vscode-pacote: web ## Gera o .vsix da extensão para a plataforma desta máquina em dist/
	@mkdir -p bin dist
	go build -trimpath -ldflags '$(RELEASE_LDFLAGS)' -o $(VSCODE_RESQUI) ./cmd/resqui
	./packaging/scripts/package-vsix.sh $(VSCODE_ALVO) $(VSCODE_RESQUI) dist $(VERSION)

.PHONY: clean
clean: ## Remove artefatos de build
	rm -rf bin dist $(DIST) $(VSCODE)/bin $(VSCODE)/out
	@mkdir -p $(DIST) && touch $(DIST)/.gitkeep
