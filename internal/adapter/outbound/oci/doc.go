// Package oci é o adaptador do motor de contêiner (Docker ou Podman) usado
// pelos serviços em contêiner (internal/adapter/outbound/containerservice):
// localiza o CLI, resolve um endpoint estritamente local, monta o ambiente do
// CLI do zero, constrói comandos flag por flag (serviço com porta efêmera em
// 127.0.0.1 e --init, cp, pull e build) e inspeciona/limpa imagens.
//
// O motor fala com um socket equivalente a root, então todas as flags são
// constantes; entradas do usuário (comando, pasta, usuário, memória, CPU,
// porta, arquivos e variáveis) entram apenas como valor de flag fixa, após a
// imagem, no tar ou no --env-file.
package oci
