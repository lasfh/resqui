package auth

import (
	"encoding/binary"
	"math/bits"
)

// md4 é o MD4 da RFC 1320. A biblioteca padrão não o traz (só existe em
// golang.org/x/crypto/md4, e marcado como obsoleto), e o NTLM não funciona sem
// ele: o "hash NT" de uma senha é MD4(UTF-16LE(senha)). São sessenta linhas,
// sem estado e sem dependência, conferidas com a suíte da própria RFC — e que
// NÃO servem para nada além do NTLM: o MD4 está quebrado há décadas.
func md4(data []byte) [16]byte {
	a0, b0, c0, d0 := uint32(0x67452301), uint32(0xefcdab89), uint32(0x98badcfe), uint32(0x10325476)

	// Preenchimento: 0x80, zeros até sobrar 8 bytes no bloco, e o tamanho em
	// BITS, little-endian.
	msg := make([]byte, 0, len(data)+72)
	msg = append(msg, data...)
	msg = append(msg, 0x80)
	for len(msg)%64 != 56 {
		msg = append(msg, 0)
	}
	msg = binary.LittleEndian.AppendUint64(msg, uint64(len(data))*8)

	var x [16]uint32
	for block := 0; block < len(msg); block += 64 {
		for i := range x {
			x[i] = binary.LittleEndian.Uint32(msg[block+4*i:])
		}
		a, b, c, d := a0, b0, c0, d0

		// Rodada 1: F(x,y,z) = (x AND y) OR (NOT x AND z).
		for i := 0; i < 16; i += 4 {
			a = bits.RotateLeft32(a+((b&c)|(^b&d))+x[i], 3)
			d = bits.RotateLeft32(d+((a&b)|(^a&c))+x[i+1], 7)
			c = bits.RotateLeft32(c+((d&a)|(^d&b))+x[i+2], 11)
			b = bits.RotateLeft32(b+((c&d)|(^c&a))+x[i+3], 19)
		}
		// Rodada 2: G(x,y,z) = maioria; constante sqrt(2).
		for i := range 4 {
			a = bits.RotateLeft32(a+((b&c)|(b&d)|(c&d))+x[i]+0x5a827999, 3)
			d = bits.RotateLeft32(d+((a&b)|(a&c)|(b&c))+x[i+4]+0x5a827999, 5)
			c = bits.RotateLeft32(c+((d&a)|(d&b)|(a&b))+x[i+8]+0x5a827999, 9)
			b = bits.RotateLeft32(b+((c&d)|(c&a)|(d&a))+x[i+12]+0x5a827999, 13)
		}
		// Rodada 3: H(x,y,z) = x XOR y XOR z; constante sqrt(3).
		for _, i := range [4]int{0, 2, 1, 3} {
			a = bits.RotateLeft32(a+(b^c^d)+x[i]+0x6ed9eba1, 3)
			d = bits.RotateLeft32(d+(a^b^c)+x[i+8]+0x6ed9eba1, 9)
			c = bits.RotateLeft32(c+(d^a^b)+x[i+4]+0x6ed9eba1, 11)
			b = bits.RotateLeft32(b+(c^d^a)+x[i+12]+0x6ed9eba1, 15)
		}
		a0, b0, c0, d0 = a0+a, b0+b, c0+c, d0+d
	}

	var out [16]byte
	binary.LittleEndian.PutUint32(out[0:], a0)
	binary.LittleEndian.PutUint32(out[4:], b0)
	binary.LittleEndian.PutUint32(out[8:], c0)
	binary.LittleEndian.PutUint32(out[12:], d0)
	return out
}
