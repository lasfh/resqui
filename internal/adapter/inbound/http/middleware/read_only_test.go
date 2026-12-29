package middleware

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lasfh/resqui/internal/application/apperr"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/shared"
)

// spyBody é o corpo de um pedido que conta as leituras: serve para o
// teste ver que a recusa veio antes de alguém tocar no corpo.
type spyBody struct {
	io.Reader
	reads int
}

// Read conta a leitura e a repassa.
func (b *spyBody) Read(p []byte) (int, error) {
	b.reads++
	return b.Reader.Read(p)
}

// fakeCheck faz as vezes da regra do serviço: devolve o erro
// combinado e guarda o que recebeu.
type fakeCheck struct {
	// err é o que a conferência responde; nil deixa editar.
	err error
	// ids são os ids recebidos, na ordem.
	ids []string
	// locale é o do contexto recebido na última chamada.
	locale i18n.Locale
}

// check guarda o id e o idioma do contexto, e devolve o erro combinado.
func (c *fakeCheck) check(ctx context.Context, id string) error {
	c.ids = append(c.ids, id)
	c.locale = i18n.FromContext(ctx)
	return c.err
}

// O envoltório pergunta à conferência pelo {id} da rota antes de chamar o
// handler: o que pode ser editado passa, e a recusa — com o status do tipo
// dela — é a resposta, sem que o handler seja chamado nem o corpo, lido.
func TestReadOnly(t *testing.T) {
	const denial = `a coleção "Pets" é sincronizada com api/pets.json e é somente leitura`
	cases := []struct {
		name       string
		err        error // o que a conferência devolve
		status     int
		wantErr    string // a mensagem da recusa devolvida ao cliente; vazia quando o pedido passa
		wantLogErr string // a mensagem interna esperada no log (quando wantLogs == 1)
		wantLogs   int    // registros de erro no log
	}{
		{"o que pode ser editado passa", nil, http.StatusOK, "", "", 0},
		{"a coleção sincronizada é recusada", apperr.Fail(apperr.Forbidden, errors.New(denial)), http.StatusForbidden, denial, "", 0},
		{
			"a falha do banco é 500 e vai para o log",
			apperr.Fail(apperr.Internal, errors.New("buscar pasta: disco cheio")),
			http.StatusInternalServerError, "error interno del servidor", "buscar pasta: disco cheio", 1,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var g logRecorder
			chk := &fakeCheck{err: c.err}
			inner := &nextHandler{}
			// Pelo roteador, para o pedido chegar com o {id} e o padrão da rota.
			mux := http.NewServeMux()
			mux.HandleFunc("PUT /api/folders/{id}", ReadOnly(chk.check, slog.New(&g))(inner.ServeHTTP))

			body := &spyBody{Reader: strings.NewReader(`{"name":"outra"}`)}
			r := withLocale(httptest.NewRequest(http.MethodPut, "/api/folders/p1", body), i18n.Es)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, r)

			if len(chk.ids) != 1 || chk.ids[0] != "p1" {
				t.Errorf("a conferência recebeu %q, quer o id da rota (p1), uma vez", chk.ids)
			}
			// O contexto é o do pedido: é dele que a regra tira o prazo e o idioma.
			if chk.locale != i18n.Es {
				t.Errorf("a conferência recebeu o contexto com o idioma %q, quer o do pedido", chk.locale)
			}
			if got := len(g.all()); got != c.wantLogs {
				t.Errorf("%d registros no log, quer %d", got, c.wantLogs)
			}
			if c.wantErr == "" {
				if inner.calls != 1 || rec.Code != http.StatusOK {
					t.Errorf("o pedido não chegou ao handler: status %d, %d chamada(s)", rec.Code, inner.calls)
				}
				return
			}
			if inner.calls != 0 {
				t.Error("o pedido recusado chegou ao handler")
			}
			if body.reads != 0 {
				t.Errorf("o corpo foi lido %d vez(es) antes da recusa", body.reads)
			}
			// As mensagens deste teste não estão no catálogo e saem como vieram;
			// a tradução da recusa tem o teste dela, logo abaixo.
			if got := responseError(t, rec, c.status, i18n.Es); got != c.wantErr {
				t.Errorf("erro = %q, quer %q", got, c.wantErr)
			}
			if c.wantLogs == 1 {
				fields := fieldsOf(g.all()[0])
				if fields["route"] != "PUT /api/folders/{id}" {
					t.Errorf("rota no log = %v, quer o padrão", fields["route"])
				}
				if loggedErr, ok := fields["error"].(error); !ok || loggedErr.Error() != c.wantLogErr {
					t.Errorf("erro no log = %v, quer %q", fields["error"], c.wantLogErr)
				}
			}
		})
	}
}

// A recusa sai no idioma do pedido, como toda recusa da API.
func TestReadOnlyInRequestLocale(t *testing.T) {
	// Uma recusa de verdade da base, com tradução no catálogo: o 403 do PATCH
	// de variáveis pelo MCP.
	denial := apperr.ValidateVariablePatch([]shared.VariablePatch{{Key: "a", Secret: new(false)}}, true)
	texts := map[i18n.Locale]string{
		i18n.PtBR: "a marca de segredo só pode ser retirada pela interface",
		i18n.En:   "the secret mark can only be removed through the interface",
		i18n.Es:   "la marca de secreto solo se puede quitar desde la interfaz",
	}
	guard := ReadOnly(func(context.Context, string) error { return denial }, nil)
	for _, l := range locales {
		inner := &nextHandler{}
		rec := httptest.NewRecorder()
		guard(inner.ServeHTTP)(rec, withLocale(httptest.NewRequest(http.MethodDelete, "/api/requests/r1", nil), l))
		if got := responseError(t, rec, http.StatusForbidden, l); got != texts[l] {
			t.Errorf("em %s = %q, quer %q", l, got, texts[l])
		}
		if inner.calls != 0 {
			t.Errorf("em %s o pedido recusado chegou ao handler", l)
		}
	}
}

// Cada rota tem o envoltório dela, e um envoltório serve a várias: o mesmo
// ReadOnly embrulha handlers diferentes sem misturá-los. Sem logger a
// falha do servidor ainda é respondida.
func TestReadOnlyWrapsEachRoute(t *testing.T) {
	guard := ReadOnly(func(_ context.Context, id string) error {
		if id == "trancada" {
			return apperr.Fail(apperr.Internal, errors.New("quebrou"))
		}
		return nil
	}, nil)
	update, remove := &nextHandler{}, &nextHandler{}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/requests/{id}", guard(update.ServeHTTP))
	mux.HandleFunc("DELETE /api/requests/{id}/examples/{eid}", guard(remove.ServeHTTP))

	// O {id} é o da requisição, e não o do exemplo.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/requests/livre/examples/trancada", nil))
	if rec.Code != http.StatusOK || remove.calls != 1 || update.calls != 0 {
		t.Errorf("DELETE do exemplo = %d (atualizar %d, remover %d)", rec.Code, update.calls, remove.calls)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/requests/trancada", nil))
	if got := responseError(t, rec, http.StatusInternalServerError, i18n.PtBR); got != "erro interno do servidor" || update.calls != 0 {
		t.Errorf("PUT trancado = %q (atualizar %d)", got, update.calls)
	}
}
