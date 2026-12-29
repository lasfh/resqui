package auth

import (
	"bytes"
	"crypto/des"
	"crypto/rc4"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func fromHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(strings.Join(strings.Fields(s), ""))
	if err != nil {
		t.Fatalf("hex inválido: %v", err)
	}
	return b
}

func TestMD4RFC1320(t *testing.T) {
	// Suíte de teste da RFC 1320, apêndice A.5.
	for in, want := range map[string]string{
		"":                           "31d6cfe0d16ae931b73c59d7e0c089c0",
		"a":                          "bde52cb31de33e46245e05fbdbd6fb24",
		"abc":                        "a448017aaf21d8525fc10ae87aa6729d",
		"message digest":             "d9130a8164549fe818874806e1c7014b",
		"abcdefghijklmnopqrstuvwxyz": "d79e1c308aa5bbcdeea8ed63df412da9",
		"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789":                   "043f8582f241db351ce627e153e7f0e4",
		"12345678901234567890123456789012345678901234567890123456789012345678901234567890": "e33b4ddc9c38f2199c3e7b164fcc0536",
	} {
		got := md4([]byte(in))
		if hex.EncodeToString(got[:]) != want {
			t.Errorf("MD4(%q) = %x, quer %s", in, got, want)
		}
	}
	// Tamanhos em volta das bordas de bloco (55, 56, 63, 64, 65, 119, 120...):
	// só confere que não estoura; a correção vem dos vetores acima e do NTLM.
	for n := range 200 {
		md4(bytes.Repeat([]byte{'x'}, n))
	}
}

// Valores comuns do [MS-NLMP] §4.2.1.
const (
	nlmpUser        = "User"
	nlmpDomain      = "Domain"
	nlmpPassword    = "Password"
	nlmpWorkstation = "COMPUTER"
)

var (
	nlmpServerChallenge = []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab, 0xcd, 0xef}
	nlmpClientChallenge = bytes.Repeat([]byte{0xaa}, 8)
	nlmpRandomKey       = bytes.Repeat([]byte{0x55}, 16)
)

// Mensagem de desafio do [MS-NLMP] §4.2.4.3 (NTLMv2).
const nlmpChallengeV2 = `
4e 54 4c 4d 53 53 50 00 02 00 00 00 0c 00 0c 00
38 00 00 00 33 82 8a e2 01 23 45 67 89 ab cd ef
00 00 00 00 00 00 00 00 24 00 24 00 44 00 00 00
06 00 70 17 00 00 00 0f 53 00 65 00 72 00 76 00
65 00 72 00 02 00 0c 00 44 00 6f 00 6d 00 61 00
69 00 6e 00 01 00 0c 00 53 00 65 00 72 00 76 00
65 00 72 00 00 00 00 00`

// Mensagem de autenticação do [MS-NLMP] §4.2.4.3 (NTLMv2).
const nlmpAuthenticateV2 = `
4e 54 4c 4d 53 53 50 00 03 00 00 00 18 00 18 00
6c 00 00 00 54 00 54 00 84 00 00 00 0c 00 0c 00
48 00 00 00 08 00 08 00 54 00 00 00 10 00 10 00
5c 00 00 00 10 00 10 00 d8 00 00 00 35 82 88 e2
05 01 28 0a 00 00 00 0f 44 00 6f 00 6d 00 61 00
69 00 6e 00 55 00 73 00 65 00 72 00 43 00 4f 00
4d 00 50 00 55 00 54 00 45 00 52 00 86 c3 50 97
ac 9c ec 10 25 54 76 4a 57 cc cc 19 aa aa aa aa
aa aa aa aa 68 cd 0a b8 51 e5 1c 96 aa bc 92 7b
eb ef 6a 1c 01 01 00 00 00 00 00 00 00 00 00 00
00 00 00 00 aa aa aa aa aa aa aa aa 00 00 00 00
02 00 0c 00 44 00 6f 00 6d 00 61 00 69 00 6e 00
01 00 0c 00 53 00 65 00 72 00 76 00 65 00 72 00
00 00 00 00 00 00 00 00 c5 da d2 54 4f c9 79 90
94 ce 1c e9 0b c9 d0 3e`

// TestNTLMv2MSNLMP reproduz os valores do [MS-NLMP] §4.2.4 um a um, até a
// AUTHENTICATE_MESSAGE inteira, byte a byte.
func TestNTLMv2MSNLMP(t *testing.T) {
	eq := func(name string, got []byte, wantHex string) {
		t.Helper()
		if want := fromHex(t, wantHex); !bytes.Equal(got, want) {
			t.Errorf("%s =\n%x\nquer\n%x", name, got, want)
		}
	}

	// §4.2.2.1.2: NTOWFv1 — é o MD4 aplicado a uma senha de verdade.
	eq("NTOWFv1", ntowfV1(nlmpPassword), "a4 f4 9c 40 65 10 bd ca b6 82 4e e7 c3 0f d8 52")

	// §4.2.4.1.1: NTOWFv2 (e LMOWFv2, que é o mesmo valor).
	key := ntowfV2(nlmpPassword, nlmpUser, nlmpDomain)
	eq("NTOWFv2", key, "0c 86 8a 40 3b fd 7a 93 a3 00 1e f2 2e f0 2e 3f")

	ch, err := ntlmParseChallenge(fromHex(t, nlmpChallengeV2))
	if err != nil {
		t.Fatal(err)
	}
	if ch.Flags != 0xe28a8233 || !bytes.Equal(ch.ServerChallenge, nlmpServerChallenge) || ch.TargetName != "Server" {
		t.Fatalf("desafio lido errado: flags %#x, alvo %q", ch.Flags, ch.TargetName)
	}
	eq("TargetInfo", ch.TargetInfo, `02 00 0c 00 44 00 6f 00 6d 00 61 00 69 00 6e 00
		01 00 0c 00 53 00 65 00 72 00 76 00 65 00 72 00 00 00 00 00`)
	if ch.Timestamp != nil {
		t.Error("o exemplo não tem MsvAvTimestamp")
	}

	// §4.2.4.1.3: temp, com Time = 0.
	temp := ntlmV2Temp(0, nlmpClientChallenge, ch.TargetInfo)
	eq("temp", temp, `01 01 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		aa aa aa aa aa aa aa aa 00 00 00 00 02 00 0c 00
		44 00 6f 00 6d 00 61 00 69 00 6e 00 01 00 0c 00
		53 00 65 00 72 00 76 00 65 00 72 00 00 00 00 00
		00 00 00 00`)

	nt, lm, base := ntlmV2Responses(key, ch.ServerChallenge, nlmpClientChallenge, temp)
	eq("LMv2 response (§4.2.4.2.1)", lm, "86 c3 50 97 ac 9c ec 10 25 54 76 4a 57 cc cc 19 aa aa aa aa aa aa aa aa")
	eq("NTProofStr (§4.2.4.2.2)", nt[:16], "68 cd 0a b8 51 e5 1c 96 aa bc 92 7b eb ef 6a 1c")
	eq("SessionBaseKey (§4.2.4.1.2)", base, "8d e4 0c ca db c1 4a 82 f1 5c b0 ad 0d e9 5c a3")

	// §4.2.4.2.3: a chave de sessão cifrada (RC4) só entra para reproduzir a
	// mensagem inteira; em HTTP não se negocia KEY_EXCH.
	cipher, _ := rc4.NewCipher(base)
	encrypted := make([]byte, 16)
	cipher.XORKeyStream(encrypted, nlmpRandomKey)
	eq("EncryptedSessionKey (§4.2.4.2.3)", encrypted, "c5 da d2 54 4f c9 79 90 94 ce 1c e9 0b c9 d0 3e")

	// §4.2.4.3: a AUTHENTICATE_MESSAGE inteira, byte a byte.
	msg := ntlmAuthenticate(ntlmAuthParams{
		User: nlmpUser, Domain: nlmpDomain, Workstation: nlmpWorkstation,
		Flags: 0xe2888235, NT: nt, LM: lm, SessionKey: encrypted,
		Version: []byte{0x05, 0x01, 0x28, 0x0a, 0x00, 0x00, 0x00, 0x0f},
	})
	eq("AUTHENTICATE_MESSAGE (§4.2.4.3)", msg, nlmpAuthenticateV2)
}

// TestNTLMv1MSNLMP não é coisa que o Resqui fale: confere o NTOWFv1 por um
// segundo caminho (a resposta NTLMv1 do §4.2.2.2.1, que é DES sobre ele) e
// deixa registrado que a decisão de só falar v2 é escolha, e não falta de peça
// na biblioteca padrão.
func TestNTLMv1MSNLMP(t *testing.T) {
	// DESL do §6: três DES-ECB com a chave de 16 bytes esticada para 21.
	desl := func(key, data []byte) []byte {
		k := append(append([]byte{}, key...), 0, 0, 0, 0, 0)
		var out []byte
		for i := 0; i < 21; i += 7 {
			// Cada 7 bytes viram 8, com um bit de paridade (ignorado) por byte.
			s := k[i : i+7]
			k8 := []byte{s[0], s[0]<<7 | s[1]>>1, s[1]<<6 | s[2]>>2, s[2]<<5 | s[3]>>3,
				s[3]<<4 | s[4]>>4, s[4]<<3 | s[5]>>5, s[5]<<2 | s[6]>>6, s[6] << 1}
			c, err := des.NewCipher(k8)
			if err != nil {
				t.Fatal(err)
			}
			block := make([]byte, 8)
			c.Encrypt(block, data)
			out = append(out, block...)
		}
		return out
	}
	got := desl(ntowfV1(nlmpPassword), nlmpServerChallenge)
	want := fromHex(t, "67 c4 30 11 f3 02 98 a2 ad 35 ec e6 4f 16 33 1c 44 bd be d9 27 84 1f 94")
	if !bytes.Equal(got, want) {
		t.Errorf("NTLMv1 response = %x, quer %x", got, want)
	}
}

func TestNTLMRespond(t *testing.T) {
	c := ntlmCredentials{User: nlmpUser, Password: nlmpPassword, Domain: nlmpDomain, Workstation: nlmpWorkstation}

	// FILETIME 0 é 1601-01-01: com esse instante, a tipo 3 que sai do desafio
	// da especificação carrega exatamente as respostas NT e LM do §4.2.4.2.
	msg, err := ntlmRespond(c, fromHex(t, nlmpChallengeV2), time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC), nlmpClientChallenge)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(msg[:12], fromHex(t, "4e 54 4c 4d 53 53 50 00 03 00 00 00")) {
		t.Errorf("cabeçalho da tipo 3: %x", msg[:12])
	}
	lm, _ := ntlmSlice(msg, 12)
	nt, _ := ntlmSlice(msg, 20)
	if !bytes.Equal(lm, fromHex(t, "86 c3 50 97 ac 9c ec 10 25 54 76 4a 57 cc cc 19 aa aa aa aa aa aa aa aa")) ||
		!bytes.HasPrefix(nt, fromHex(t, "68 cd 0a b8 51 e5 1c 96 aa bc 92 7b eb ef 6a 1c")) {
		t.Errorf("respostas LM/NT fora do exemplo:\n%x\n%x", lm, nt)
	}
	// Flags: as do servidor menos o que não fazemos (KEY_EXCH e VERSION aqui).
	if flags := uint32(msg[60]) | uint32(msg[61])<<8 | uint32(msg[62])<<16 | uint32(msg[63])<<24; flags != 0xa08a8201 {
		t.Errorf("flags da tipo 3 = %#x, quer 0xa08a8201", flags)
	}

	if got := ntlmFiletime(time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC)); got != 116444736000000000 {
		t.Errorf("FILETIME da época Unix = %d", got)
	}
	if got := ntlmFiletime(time.Date(1601, 1, 1, 0, 0, 0, 0, time.UTC)); got != 0 {
		t.Errorf("FILETIME de 1601 = %d", got)
	}

	// Tipo 1: 32 bytes, flags mínimas — sem SIGN, SEAL nem KEY_EXCH.
	if got, want := hex.EncodeToString(ntlmNegotiate()), "4e544c4d53535000"+"01000000"+"058288a0"+"0000000020000000"+"0000000020000000"; got != want {
		t.Errorf("tipo 1 = %s\n   quer %s", got, want)
	}

	// Usuário no formato DOMINIO\usuario e UPN.
	for _, tc := range []struct{ in, dom, usr, wantDom string }{
		{`CORP\ana`, "", "ana", "CORP"},
		{`ana`, "CORP", "ana", "CORP"},
		{`CORP\ana`, "OUTRO", `CORP\ana`, "OUTRO"},
		{`ana@corp.example`, "", "ana@corp.example", ""},
		{`ana`, "", "ana", ""},
		{`\ana`, "", `\ana`, ""},
	} {
		u, d := ntlmSplitUser(ntlmCredentials{User: tc.in, Domain: tc.dom})
		if u != tc.usr || d != tc.wantDom {
			t.Errorf("separar(%q, %q) = (%q, %q)", tc.in, tc.dom, u, d)
		}
	}

	// Senha fora do ASCII: a conversão para UTF-16 é de verdade. O valor é o
	// MD4 de "é" (U+00E9) em UTF-16LE, e não o dos dois bytes do UTF-8
	// alargados, que é o que o curl calcula.
	if got, widened := ntowfV1("é"), md4([]byte{0xc3, 0x00, 0xa9, 0x00}); bytes.Equal(got, widened[:]) {
		t.Error("a senha foi alargada byte a byte em vez de convertida para UTF-16")
	} else if expected := md4([]byte{0xe9, 0x00}); !bytes.Equal(got, expected[:]) {
		t.Errorf("NTOWFv1 de senha acentuada = %x", got)
	}

	// Servidor que só oferece NTLMv1 (sem TargetInfo): recusa explícita.
	v1 := fromHex(t, `4e 54 4c 4d 53 53 50 00 02 00 00 00 0c 00 0c 00 38 00 00 00 33 82 02 e2
		01 23 45 67 89 ab cd ef 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00 00
		06 00 70 17 00 00 00 0f 53 00 65 00 72 00 76 00 65 00 72 00`)
	if _, err := ntlmRespond(c, v1, time.Now(), nlmpClientChallenge); err == nil || !strings.Contains(err.Error(), "NTLMv1") {
		t.Errorf("esperava recusa de NTLMv1, veio %v", err)
	}
	// Lixo e mensagens truncadas não podem derrubar o processo.
	truncated := fromHex(t, nlmpChallengeV2)
	outOfBounds := append([]byte{}, truncated...)
	outOfBounds[44], outOfBounds[45], outOfBounds[46], outOfBounds[47] = 0xff, 0xff, 0xff, 0x7f // offset do TargetInfo
	for _, bad := range [][]byte{nil, []byte("NTLMSSP\x00"), truncated[:40], bytes.Repeat([]byte{0xff}, 64), outOfBounds} {
		if _, err := ntlmRespond(c, bad, time.Now(), nlmpClientChallenge); err == nil {
			t.Errorf("mensagem inválida aceita: %d bytes", len(bad))
		}
	}
}

// FuzzNTLMParseChallenge: a mensagem tipo 2 vem da rede. Qualquer sequência de
// bytes tem de ser lida ou recusada sem pânico.
func FuzzNTLMParseChallenge(f *testing.F) {
	seed, _ := hex.DecodeString(strings.Join(strings.Fields(nlmpChallengeV2), ""))
	f.Add(seed)
	f.Add(seed[:40])
	f.Add([]byte("NTLMSSP\x00\x02\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, m []byte) {
		c := ntlmCredentials{User: "u", Password: "p"}
		if msg, err := ntlmRespond(c, m, time.Unix(0, 0), nlmpClientChallenge); err == nil && len(msg) < 64 {
			t.Fatalf("tipo 3 curta demais: %d bytes", len(msg))
		}
	})
}

func TestNTLMFromHeader(t *testing.T) {
	type2 := fromHex(t, nlmpChallengeV2)
	token, has, err := ntlmFromHeader([]string{"Negotiate", "NTLM " + base64.StdEncoding.EncodeToString(type2)})
	if err != nil || !has || !bytes.Equal(token, type2) {
		t.Errorf("token = %x, has=%v, %v", token, has, err)
	}
	if token, has, err := ntlmFromHeader([]string{"Negotiate, NTLM"}); token != nil || !has || err != nil {
		t.Errorf("só a oferta: token=%x has=%v %v", token, has, err)
	}
	if _, has, _ := ntlmFromHeader([]string{"Negotiate", `Basic realm="x"`}); has {
		t.Error("não há NTLM entre os desafios")
	}
	if _, _, err := ntlmFromHeader([]string{"NTLM ab.cd"}); err == nil {
		t.Error("token que não é base64 deveria ser erro")
	}
}

func TestNTLMSign(t *testing.T) {
	sch := newScheme(t, KindNTLM, Params{"username": `CORP\ana`, "password": "p"}, Options{})
	req, _ := http.NewRequest("GET", "http://example.com/", nil)
	// O NTLM autentica a conexão: não há o que Sign possa pôr na requisição.
	if err := sch.Sign(req); !errors.Is(err, ErrNeedsChallenge) || req.Header.Get("Authorization") != "" {
		t.Errorf("erro = %v", err)
	}
	if _, err := New(KindNTLM, Params{"password": "p"}, Options{}); !errors.Is(err, ErrIncomplete) {
		t.Errorf("sem usuário: %v", err)
	}
}
