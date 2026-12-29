# Distribuição do Resqui (Fase 1)

Este diretório concentra os arquivos e scripts usados para gerar os pacotes de instalação do **Resqui** para macOS, Linux, Windows e editores (VS Code Marketplace e Open VSX).

## Artefatos gerados

| Plataforma                                                                                      | Formato                     | Caminho instalado                                                               |
| ----------------------------------------------------------------------------------------------- | --------------------------- | ------------------------------------------------------------------------------- |
| macOS (`arm64`, `amd64`)                                                                        | `.dmg` e `.app.zip`         | `/Applications/Resqui.app`                                                      |
| Linux (`amd64`, `arm64`)                                                                        | `.deb` e `.rpm`             | `/usr/bin/resqui` + `/usr/share/applications/resqui.desktop` + ícones `hicolor` |
| Linux (`amd64`, `arm64`)                                                                        | `.tar.gz` + `install.sh`    | `~/.local/bin/resqui` + `~/.local/share/applications/resqui.desktop`            |
| Windows (`amd64`, `arm64`)                                                                      | `-setup.exe` (Inno Setup 6) | `%LOCALAPPDATA%\Programs\Resqui\resqui.exe` (sem Admin, com `PATH` opcional)    |
| Windows (`amd64`, `arm64`)                                                                      | `.zip` portátil             | onde o usuário extrair                                                          |
| Editores (`darwin-arm64`, `darwin-x64`, `linux-x64`, `linux-arm64`, `win32-x64`, `win32-arm64`) | `.vsix` por plataforma      | gerenciado pelo VS Code / Cursor / Windsurf / VSCodium                          |

Todos os pacotes de uma release vêm acompanhados de `checksums.txt` (SHA-256).

## Comandos locais

```sh
# macOS: gera dist/resqui-<versão>-darwin-<arch>.dmg e .app.zip
make dmg VERSION=0.1.0

# Extensão do editor: gera dist/resqui-<target>-<versão>.vsix
make vscode-pacote VERSION=0.1.0

# Linux (no Linux ou cruzado; defina SKIP_NFPM=1 para pular .deb/.rpm):
./packaging/scripts/package-linux.sh <caminho-binário> amd64 0.1.0 dist

# Windows (gera .zip; no Windows com Inno Setup 6 gera também -setup.exe):
./packaging/scripts/package-windows.sh <caminho-resqui.exe> amd64 0.1.0 dist
```

No Linux, quem baixar o `.tar.gz` pode instalar ou remover com:

```sh
./install.sh
./install.sh --uninstall
```

Ou instalar direto da última release do GitHub:

```sh
curl -fsSL https://github.com/lasfh/resqui/releases/latest/download/install.sh | sh
```

## Publicando uma nova release (GitHub Actions)

O workflow [.github/workflows/release.yml](../.github/workflows/release.yml) roda em push de tags `v*` ou manualmente via **Actions › Release › Run workflow**.

```sh
git tag v0.1.0
git push origin v0.1.0
```

O pipeline:

1. Valida o frontend (`i18n:check`, testes, lint, build), a extensão VS Code (`tsc`, testes) e o backend Go (`gofmt`, `vet` multiplataforma, `go test -race`).
2. Compila e empacota **macOS** (`macos-latest`, com CGO para o tray), **Linux** (`ubuntu-latest`, com nFPM) e **Windows** (`windows-latest`, com Inno Setup 6).
3. Gera `checksums.txt` e publica o **GitHub Release** com todos os artefatos.
4. Publica automaticamente os 6 `.vsix`:
   - **VS Code Marketplace**: via **Trusted Publishing (OIDC)**.
   - **Open VSX Registry** _(opcional)_: via secret `OVSX_PAT` (Cursor, Windsurf, VSCodium).
   - _(Opcional)_ `APPLE_SIGN_IDENTITY`: identidade Developer ID para assinatura no macOS (sem ela, usa assinatura ad-hoc `-`).
