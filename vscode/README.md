# Resqui

Local-first API client, mock server, and container service platform — directly inside VS Code.

[Website](https://resqui.com) · [GitHub](https://github.com/lasfh/resqui) · [Releases](https://github.com/lasfh/resqui/releases) · [Report an Issue](https://github.com/lasfh/resqui/issues)

## Features

- **Full API Client in an Editor Tab** — Test **HTTP/1.1–3**, **GraphQL**, **gRPC** (unary & streaming via Server Reflection or `.proto`), **SSE**, and **WebSocket** without leaving your editor. Includes environments, 14 auth schemes (including OAuth 2.0 with PKCE), `pm.*` scripts, chained flows, collection runner, and a built-in load benchmark.
- **OpenAPI & Swagger Sync** — Automatically detects Swagger 2.0 and OpenAPI 3.x files in your workspace, lists them in the **API documents** sidebar view (deduplicating sibling `.json`/`.yaml` specs), and keeps collections synced as you save.
- **CodeLens on Every Operation** — Click **Test in Resqui** directly above any path/method in your OpenAPI or Swagger document to jump straight to that request.
- **Mocks & Container Services** — Create static or JavaScript mocks (HTTP, SSE, WebSocket), inspect live mock traffic, and run Docker or Podman container services behind a single local mock port.
- **Optional AI & MCP Integration** — Generate mocks, request bodies, and container services with **Claude**, **OpenAI**, **Gemini**, **LM Studio**, or **Ollama** (provider API keys are stored in your OS keyring with automatic SQLite fallback).

## Getting Started

1. Install **Resqui** from the Marketplace.
2. Open the **Resqui** icon in the Activity Bar or run **Resqui: Open interface** from the Command Palette.
3. Open any `openapi.yaml` or `swagger.json` file in your workspace and click **Test in Resqui** (CodeLens) or the editor title button to sync it as a live collection.

## Commands

| Command                         | Description                                                                  |
| ------------------------------- | ---------------------------------------------------------------------------- |
| `Resqui: Open interface`        | Open the full Resqui workspace in an editor tab.                             |
| `Resqui: Open API document`     | Sync a Swagger/OpenAPI file as a read-only collection and open it in Resqui. |
| `Resqui: Refresh API documents` | Rescan the workspace for Swagger and OpenAPI documents.                      |
| `Resqui: Restart server`        | Restart the background Resqui server for the current window.                 |
| `Resqui: Show log`              | Open the Resqui output channel for troubleshooting.                          |

## Settings

| Setting                    | Default  | Description                                                                                                                                     |
| -------------------------- | -------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| `resqui.autoStart`         | `always` | When to start the background server on workspace open: `always`, `whenUsed`, or `never`.                                                        |
| `resqui.docs.detect`       | `true`   | Automatically detect Swagger and OpenAPI documents in the workspace.                                                                            |
| `resqui.docs.notify`       | `true`   | Offer once per workspace to open detected API documents.                                                                                        |
| `resqui.codeLens.enabled`  | `true`   | Show the **Test in Resqui** CodeLens above each operation in API specs.                                                                         |
| `resqui.followEditorTheme` | `true`   | Adapt Resqui's interface colors to the active VS Code color theme.                                                                              |
| `resqui.binaryPath`        | `""`     | Custom path to the `resqui` binary. Empty uses the bundled binary, then `PATH`, then `/Applications/Resqui.app` on macOS. _(User setting only)_ |
| `resqui.databasePath`      | `""`     | Custom SQLite database path. Empty creates one isolated database per workspace in extension storage. _(User setting only)_                      |

## Links & License

- **Website**: [resqui.com](https://resqui.com)
- **Source & Documentation**: [github.com/lasfh/resqui](https://github.com/lasfh/resqui)
- **License**: [Apache-2.0](https://github.com/lasfh/resqui/blob/main/LICENSE)
