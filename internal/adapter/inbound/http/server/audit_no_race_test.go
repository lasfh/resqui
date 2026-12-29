//go:build !race

package server

// comCorrida diz se o teste roda com o detector de corridas (ver
// audit_race_test.go).
const comCorrida = false
