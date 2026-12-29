//go:build race

package mockjs

// raceFactor escala prazos internos apenas em execuções com -race, evitando
// falsos timeouts em cargas de vários MiB sem alterar o comportamento normal.
const raceFactor = 4
