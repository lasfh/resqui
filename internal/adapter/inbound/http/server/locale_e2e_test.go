package server

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/lasfh/resqui/internal/application/dto"
	"github.com/lasfh/resqui/internal/domain/collection"
	_ "github.com/lasfh/resqui/internal/infrastructure/i18n/catalog"
)

// portugueseReference é o que o percurso de ponta a ponta recolheu na
// árvore do commit 194d4cc, antes da tradução (ver locale_e2e_scenarios_test.go).
const portugueseReference = "testdata/idioma_ponta_ptbr.json"

// TestEndToEndUsesRequestLocale é a prova de ponta a ponta da tradução do
// servidor: a API de verdade, pelos caminhos que põem texto do servidor na
// tela — entrada recusada, importação com avisos e com nomes inventados,
// execução com erro de rede, de script e de autenticação, rodada por SSE que
// para, fluxo, geração de código, OAuth 2.0 e o histórico.
//
//   - Sem idioma, e com pt-BR pedido, cada texto é byte a byte o da árvore de
//     antes da tradução.
//   - Em inglês e em espanhol, os mesmos textos saem sem nenhuma palavra nem
//     letra do português; o que vem de fora (o erro do sistema, a mensagem
//     do chai, o nome que a pessoa deu) já não tem português nos cenários.
func TestEndToEndUsesRequestLocale(t *testing.T) {
	if testing.Short() {
		t.Skip("percurso de ponta a ponta")
	}
	raw, err := os.ReadFile(portugueseReference)
	if err != nil {
		t.Fatal(err)
	}
	var reference []screenText
	if err := json.Unmarshal(raw, &reference); err != nil {
		t.Fatal(err)
	}

	// O detector precisa enxergar o português da referência: sem isso, um
	// detector cego passaria qualquer tradução.
	withPortuguese := 0
	for _, x := range reference {
		if _, ok := leftoverPortuguese(x.Message); ok {
			withPortuguese++
		}
	}
	if withPortuguese < 50 {
		t.Fatalf("o detector achou português em só %d dos %d textos da referência", withPortuguese, len(reference))
	}

	for _, locale := range []string{"", "pt-BR", "pt", "pt-PT;q=0.9, en;q=0.5"} {
		texts := runE2EJourney(t, locale)
		if !slices.Equal(texts, reference) {
			for i := range max(len(texts), len(reference)) {
				var got, want screenText
				if i < len(texts) {
					got = texts[i]
				}
				if i < len(reference) {
					want = reference[i]
				}
				if got != want {
					t.Errorf("Accept-Language %q, texto %d:\n got %+v\nquer %+v", locale, i, got, want)
				}
			}
		}
	}

	for _, locale := range []string{"en", "es", "en-US,en;q=0.9", "es-MX", "fr"} {
		texts := runE2EJourney(t, locale)
		if !slices.Equal(locations(texts), locations(reference)) {
			t.Errorf("Accept-Language %q: os textos não saíram dos mesmos lugares que em pt-BR", locale)
		}
		translated := 0
		ptByLocation := map[string][]string{}
		for _, x := range reference {
			ptByLocation[x.Where] = append(ptByLocation[x.Where], x.Message)
		}
		for _, x := range texts {
			if word, ok := leftoverPortuguese(x.Message); ok {
				t.Errorf("Accept-Language %q, %s: sobrou português (%q) em %q", locale, x.Where, word, x.Message)
			}
			if !slices.Contains(ptByLocation[x.Where], x.Message) {
				translated++
			}
		}
		if translated < withPortuguese {
			t.Errorf("Accept-Language %q: só %d textos mudaram, e %d tinham português", locale, translated, withPortuguese)
		}
	}
}

// locations são os lugares dos textos, em ordem: a estrutura da resposta, que
// não depende do idioma. O histórico sai ordenado pelo texto, e por isso a
// comparação é da lista ordenada.
func locations(texts []screenText) []string {
	out := make([]string, len(texts))
	for i, x := range texts {
		out[i] = x.Where
	}
	slices.Sort(out)
	return out
}

// portugueseOnlyLetters não existem no espanhol nem no inglês.
const portugueseOnlyLetters = "ãõçêôâà"

// portugueseOnlyWords são palavras do português que não existem no inglês
// nem no espanhol (ou existem com outro sentido que uma tradução nunca
// usaria). As que o espanhol também tem — de, que, para, campo, valor, dos,
// por — ficam de fora, para o detector não acusar uma tradução certa.
var portugueseOnlyWords = map[string]bool{
	"um": true, "uma": true, "uns": true, "umas": true, "em": true, "ou": true, "ao": true,
	"aos": true, "na": true, "nas": true, "pela": true, "pelas": true, "mais": true, "sem": true,
	"tem": true, "foi": true, "foram": true, "ficou": true, "deve": true, "pode": true,
	"isso": true, "esse": true, "essa": true, "aqui": true, "agora": true, "ainda": true,
	"nenhum": true, "nenhuma": true, "nome": true, "linha": true, "coluna": true, "erro": true,
	"falha": true, "exemplo": true, "chave": true, "caminho": true, "corpo": true, "pasta": true,
	"arquivo": true, "fluxo": true, "rodada": true, "passo": true, "obrigatório": true,
	"obrigatória": true, "colecao": true, "requisicao": true,
}

// leftoverPortuguese procura, letra por letra e palavra por palavra, um sinal
// de português no texto, e devolve o que achou.
func leftoverPortuguese(text string) (string, bool) {
	lower := strings.ToLower(text)
	if i := strings.IndexAny(lower, portugueseOnlyLetters); i >= 0 {
		return lower[i:min(len(lower), i+16)], true
	}
	for w := range strings.FieldsFuncSeq(lower, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if portugueseOnlyWords[w] {
			return w, true
		}
	}
	return "", false
}

// leftoverPortuguese acusa o texto em português e deixa passar o inglês e o
// espanhol: é o detector da prova de ponta a ponta.
func TestLeftoverPortuguese(t *testing.T) {
	for text, want := range map[string]bool{
		"buscar requisição: não encontrado":                       true,
		"o corpo passa do limite de 5 MiB":                        true,
		"Em \"item 4\", o item não pôde ser lido":                 true,
		"campo authId obrigatório":                                true,
		"get request: not found":                                  false,
		"obtener la solicitud: no encontrado":                     false,
		"el cuerpo supera el límite de 5 MiB":                     false,
		"dial tcp 127.0.0.1:1: connect: connection refused":       false,
		"En \"item 4\", el elemento no se pudo leer y se ignoró.": false,
		"{\"mail\": \"usuario@exemplo.com\"}":                     true,
		"{\"mail\": \"user@example.com\"}":                        false,
	} {
		if _, got := leftoverPortuguese(text); got != want {
			t.Errorf("leftoverPortuguese(%q) = %v, quer %v", text, got, want)
		}
	}
}

// O motivo com que a sessão de WebSocket termina vai para o resumo e para o
// histórico: um envio que falha encerra a sessão com a frase do erro no idioma
// do ?lang= do aperto de mão, e a saída de erro diz o mesmo.
func TestWebSocketCloseReasonUsesLangParam(t *testing.T) {
	target := echoUpstream(t, nil)
	h := newHarness(t)
	want := map[string]string{
		"":   "conteúdo binário inválido: illegal base64 data at input byte 0",
		"en": "invalid binary content: illegal base64 data at input byte 0",
		"es": "contenido binario no válido: illegal base64 data at input byte 0",
	}
	for lang, phrase := range want {
		t.Run("lang="+lang, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			addr := "ws" + strings.TrimPrefix(h.srv.URL, "http") + "/api/ws"
			if lang != "" {
				addr += "?lang=" + lang
			}
			c, _, err := websocket.Dial(ctx, addr, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer c.CloseNow()
			req := &collection.Request{Name: "ws", Method: "GET", URL: "ws" + strings.TrimPrefix(target.URL, "http")}
			if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "start", Request: req, SaveHistory: new(false)}); err != nil {
				t.Fatal(err)
			}
			if s := readFrame(t, ctx, c); s.Type != "open" {
				t.Fatalf("abertura = %+v", s)
			}
			if err := wsjson.Write(ctx, c, dto.WSClientFrame{Type: "send", Binary: true, Data: "%%%"}); err != nil {
				t.Fatal(err)
			}
			errFrame := readFrame(t, ctx, c)
			if errFrame.Type != "error" || errFrame.Error != phrase {
				t.Errorf("erro = %+v, quer %q", errFrame, phrase)
			}
			closed := readFrame(t, ctx, c)
			if closed.Type != "closed" || closed.Response == nil || closed.Response.Close == nil || closed.Response.Close.Reason != phrase {
				t.Errorf("resumo = %+v, quer o motivo %q", closed.Response, phrase)
			}
		})
	}
}
