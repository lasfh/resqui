//go:build race

package server

// comCorrida diz se o teste roda com o detector de corridas, que deixa o
// código de dez a trinta vezes mais lento: os testes de auditoria que medem
// tempo ou movem dezenas de MiB usam isto para ajustar o tamanho do caso.
const comCorrida = true
