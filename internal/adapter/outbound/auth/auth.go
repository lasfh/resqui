// Package auth aplica autenticação a requisições HTTP de saída a partir do
// tipo e do mapa de parâmetros no formato do Postman (já com variáveis
// resolvidas). O pacote não conhece o domínio nem o banco do Resqui.
//
// O [Signer] devolvido por [New] expõe dois caminhos:
//   - Sign altera uma requisição pronta sem tocar a rede (preview, cURL, testes).
//   - Wrap envolve o http.RoundTripper para execuções reais.
//
// Assinar dentro do transporte garante que cada salto de redirecionamento
// receba uma assinatura refeita sobre um clone da requisição original — evitando
// que credenciais fora de Authorization (ex.: X-Amz-Security-Token, API key em
// header próprio) vazem para outra origem. Por padrão, credenciais só seguem
// para a mesma origem (ou promoção http→https no mesmo host), salvo
// WrapOptions.FollowAuth.
//
// Segredos: nenhuma mensagem de erro inclui valores de parâmetros, apenas o
// nome do campo. Credenciais ficam em [Secret] (mascaradas em fmt, slog e JSON),
// e respostas de erro de servidores OAuth 2.0 incluem apenas `error` e
// `error_description`, truncados e sem caracteres de controle.
//
// OAuth 2.0: New("oauth2", ...) apenas anexa `accessToken`. Obtenção, cache e
// renovação ficam com [TokenManager] e [OAuth2Config]. Fluxos com navegador
// retornam [ErrInteractionRequired] quando não há token válido guardado.
//
// NTLM (experimental): apenas NTLMv2 sobre HTTP/1.1 em conexão particular por
// requisição (exige *http.Transport e GetBody para três envios). Não faz
// Negotiate/Kerberos, MIC, channel bindings nem proxy (407).
//
// Divergências deliberadas em relação ao Postman:
//   - Campos obrigatórios ausentes retornam erro ([ErrIncomplete]) em vez de
//     enviar sem assinatura (exceto bearer/oauth2 sem token, apikey sem nome e
//     basic sem usuário/senha, que não enviam header).
//   - Redirecionamento compara origem completa (esquema, host e porta) ou
//     promoção http→https no mesmo host.
//   - Parâmetros inseridos na query são anexados ao fim sem reordenar ou
//     recodificar o restante.
//   - Digest: parser completo de WWW-Authenticate, preferência por `auth`,
//     algoritmo do desafio vence o configurado, `stale=true` permite uma
//     repetição, `realm`/`nonce` pré-preenchidos não insistem no mesmo nonce
//     sem stale, `userhash` suportado, `algorithm`/`qop`/`nc` sem aspas e
//     variantes `-sess` sempre enviam `nc`/`cnonce`.
//   - OAuth 1.0a: parâmetros do header separados por vírgula e espaço; hash do
//     corpo cobre qualquer corpo não-formulário (inclusive multipart).
//   - AWS v4: não assina headers mutáveis por proxies/transporte; URL
//     pré-assinada assina só host, usa `X-Amz-Expires=86400` por padrão e
//     cobre o corpo fora do S3; porta padrão é removida do Host.
//   - Hawk: `extraData` com quebra de linha é recusado.
//   - JWT/ASAP: header e payload são compactados sem reinterpretar JSON
//     (preserva ordem e inteiros grandes); chaves privadas aceitam PKCS#1,
//     SEC1 e PKCS#8; ASAP exige `exp` inteiro em segundos.
//   - OAuth 2.0: PKCE S256 aplicado também em `authorization_code` simples;
//     fluxo implícito não é conduzido; `tokenType=mac` é erro; Basic aplica
//     form-urlencode (RFC 6749 §2.3.1); pedido de token não segue redirect.
//   - NTLM: apenas v2; `usuario@dominio` (UPN) mantém domínio vazio;
//     respostas somente Negotiate retornam o 401 original.
package auth

import (
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lasfh/resqui/internal/domain/i18n"
)

// Os tipos de autenticação que New conhece. Os nomes são os do Postman, que
// são também os que o modelo do Resqui grava.
const (
	KindNone     = "none"
	KindBearer   = "bearer"
	KindBasic    = "basic"
	KindAPIKey   = "apikey"
	KindDigest   = "digest"
	KindOAuth1   = "oauth1"
	KindOAuth2   = "oauth2"
	KindAWSv4    = "awsv4"
	KindHawk     = "hawk"
	KindNTLM     = "ntlm"
	KindJWT      = "jwt"
	KindEdgeGrid = "edgegrid"
	KindASAP     = "asap"
)

// Kinds lista os tipos aceitos por New, em ordem alfabética. Serve a quem
// importa uma coleção e precisa avisar que um tipo não é suportado.
func Kinds() []string {
	kinds := []string{KindNone, KindBearer, KindBasic, KindAPIKey, KindDigest, KindOAuth1, KindOAuth2,
		KindAWSv4, KindHawk, KindNTLM, KindJWT, KindEdgeGrid, KindASAP}
	slices.Sort(kinds)
	return kinds
}

// Erros que quem chama pode querer distinguir. Nenhum carrega valor de
// credencial.
var (
	// ErrIncomplete marca a configuração a que só faltam campos obrigatórios —
	// em oposição à que tem um valor inválido. Quem preferir o comportamento do
	// Postman (enviar sem assinar, com um aviso) testa com errors.Is.
	ErrIncomplete = i18n.New("auth: faltam campos obrigatórios")

	// ErrNeedsChallenge é o que Sign devolve num esquema que só consegue
	// assinar depois de ver a resposta do servidor: Digest sem realm e nonce
	// pré-preenchidos, e NTLM sempre. O caminho desses esquemas é Wrap.
	ErrNeedsChallenge = i18n.New("auth: este esquema precisa do desafio do servidor para assinar")

	// ErrBodyNotReplayable é devolvido quando o esquema precisa ler o corpo
	// (para assiná-lo) ou reenviá-lo e a requisição não oferece GetBody.
	// Assinar um hash de corpo vazio no lugar seria errar em silêncio.
	ErrBodyNotReplayable = i18n.New("auth: o corpo da requisição não pode ser relido (falta GetBody)")

	// ErrNTLMConnection é devolvido quando a mensagem tipo 3 do NTLM não saiu
	// pela conexão que trouxe o desafio. O servidor guarda o desafio por
	// conexão; por outra, ele responderia um 401 sem explicação nenhuma.
	ErrNTLMConnection = i18n.New("auth: o servidor fechou a conexão no meio da autenticação NTLM, que exige a mesma conexão TCP nas três idas")
)

// FieldError aponta um parâmetro que impediu a configuração. Reason é texto
// fixo: nunca traz o valor que o usuário escreveu.
type FieldError struct {
	// Field é o nome do atributo, como o Postman o grava. Não se traduz: é o
	// nome que a pessoa encontra no arquivo e na interface.
	Field string
	// Reason diz o que há de errado com ele, em português.
	Reason string
	// Missing distingue o campo vazio do campo com valor inválido.
	Missing bool

	// reasonErr é o Reason como erro do i18n, de onde sai a tradução. Fica nil
	// no FieldError montado fora do pacote, que sai com o Reason como está.
	reasonErr error
}

// missingField é o FieldError do campo obrigatório vazio.
func missingField(field string) FieldError {
	reason := i18n.New("obrigatório")
	return FieldError{Field: field, Reason: reason.Error(), Missing: true, reasonErr: reason}
}

// invalidField é o FieldError do campo com valor que não serve. reason vem
// do i18n e é texto fixo, como o Reason que ele vira.
func invalidField(field string, reason error) FieldError {
	return FieldError{Field: field, Reason: reason.Error(), reasonErr: reason}
}

// err é a frase do campo, que se deixa traduzir quando o reason também se
// deixa.
func (f FieldError) err() error {
	if f.reasonErr != nil {
		return i18n.Errorf("campo %s %v", f.Field, f.reasonErr)
	}
	return i18n.Errorf("campo %s %s", f.Field, f.Reason)
}

// ConfigError reúne tudo que há de errado na configuração de um esquema. New
// confere todos os campos antes de devolver, para a interface poder marcar de
// uma vez os que precisam de atenção.
type ConfigError struct {
	// Kind é o tipo de autenticação.
	Kind string
	// Fields tem um item por campo com problema, na ordem em que foram lidos.
	Fields []FieldError
}

// Error lista os campos com o motivo de cada um, num texto que a interface
// pode mostrar direto: nenhum valor entra nele.
func (e *ConfigError) Error() string { return e.message().Error() }

// Unwrap devolve a mesma mensagem de Error, montada pelo i18n: é por ela que
// i18n.Localize traduz um ConfigError, que é um tipo daqui e não do i18n.
// Não há causa por trás — os motivos entram na frase como texto (%v), e não
// na cadeia —, então errors.Is e errors.As não acham nada de novo nela.
func (e *ConfigError) Unwrap() error { return e.message() }

// message monta a frase inteira — o tipo e um trecho por campo, unidos por
// "; " — a cada chamada: os campos são exportados e podem ter mudado.
func (e *ConfigError) message() error {
	fields := make(fieldList, len(e.Fields))
	for i, f := range e.Fields {
		fields[i] = f.err()
	}
	return i18n.Errorf("configurar autenticação %s: %v", e.Kind, fields)
}

// fieldList junta os trechos dos campos com "; ". Não é do i18n: a
// junção não tem palavra a traduzir, e Localize, ao achar um erro de fora
// com várias causas, troca no texto dele cada causa pela tradução.
type fieldList []error

func (l fieldList) Error() string {
	parts := make([]string, len(l))
	for i, f := range l {
		parts[i] = f.Error()
	}
	return strings.Join(parts, "; ")
}

func (l fieldList) Unwrap() []error { return l }

// Is faz errors.Is(err, ErrIncomplete) valer só quando TODOS os problemas são
// de campo vazio: um valor inválido no meio muda a natureza do erro.
func (e *ConfigError) Is(target error) bool {
	if target != ErrIncomplete || len(e.Fields) == 0 {
		return false
	}
	for _, f := range e.Fields {
		if !f.Missing {
			return false
		}
	}
	return true
}

// Options injeta o que os esquemas tirariam do ambiente. Existe para os testes
// reproduzirem os vetores oficiais; o valor zero é o de produção.
type Options struct {
	// Now é o relógio. nil usa time.Now.
	Now func() time.Time
	// NewNonce gera o valor aleatório de uma assinatura quando o parâmetro
	// correspondente vem vazio: o cnonce do Digest, o oauth_nonce do OAuth 1,
	// o nonce do Hawk e do EdgeGrid, o jti do ASAP. nil usa crypto/rand, no
	// formato de cada esquema.
	NewNonce func() string
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// nonce devolve o valor injetado ou, sem injeção, o que fallback gerar.
func (o Options) nonce(fallback func() string) string {
	if o.NewNonce != nil {
		return o.NewNonce()
	}
	return fallback()
}

// scheme é o que o Signer pede a cada tipo de autenticação.
type scheme interface {
	// sign aplica a credencial em req, alterando-a no lugar.
	sign(req *http.Request) error
}

// challenger é o esquema cuja credencial depende de uma resposta do servidor
// (Digest e NTLM): ele traz o próprio transporte.
type challenger interface {
	wrap(base http.RoundTripper, o WrapOptions) http.RoundTripper
}

// Signer é um esquema de autenticação configurado e validado. É imutável
// depois de criado e pode ser usado por várias goroutines.
type Signer struct {
	kind   string
	scheme scheme
}

// New cria o esquema do tipo dado a partir dos parâmetros, que usam os nomes
// de atributo do Postman e já chegam com as variáveis resolvidas. Tudo é
// conferido aqui — algoritmo, chave privada, JSON, números —, para que o
// problema apareça ao configurar, e não no meio de um envio. O erro é um
// *ConfigError que cita os campos, nunca os valores.
//
// Os tipos aceitos são os de Kinds; "noauth" vale como "none". "inherit" não
// é um esquema: quem chama resolve a herança antes.
func New(kind string, p Params, opts Options) (*Signer, error) {
	k := strings.ToLower(strings.TrimSpace(kind))
	if k == "noauth" {
		k = KindNone
	}
	r := &reader{kind: k, p: p}
	var sch scheme
	switch k {
	case KindNone:
		sch = noAuth{}
	case KindBearer:
		sch = newBearer(r)
	case KindBasic:
		sch = newBasic(r)
	case KindAPIKey:
		sch = newAPIKey(r)
	case KindOAuth2:
		sch = newOAuth2(r)
	case KindDigest:
		sch = newDigest(r, opts)
	case KindAWSv4:
		sch = newAWSv4(r, opts)
	case KindOAuth1:
		sch = newOAuth1(r, opts)
	case KindHawk:
		sch = newHawk(r, opts)
	case KindJWT:
		sch = newJWT(r)
	case KindASAP:
		sch = newASAP(r, opts)
	case KindEdgeGrid:
		sch = newEdgeGrid(r, opts)
	case KindNTLM:
		sch = newNTLM(r, opts)
	case "inherit":
		return nil, i18n.New("configurar autenticação: a herança precisa ser resolvida por quem chama")
	case "":
		return nil, i18n.New("configurar autenticação: tipo vazio")
	default:
		return nil, i18n.Errorf("configurar autenticação: tipo %q não suportado", k)
	}
	if err := r.err(); err != nil {
		return nil, err
	}
	return &Signer{kind: k, scheme: sch}, nil
}

// Kind devolve o tipo com que o esquema foi criado.
func (s *Signer) Kind() string { return s.kind }

// Sign aplica a credencial em req, sem tocar a rede: põe headers, acrescenta
// parâmetros à query e, no OAuth 1 com os parâmetros no corpo, troca o corpo.
// É o que o preview e a exportação usam. Assinar duas vezes a mesma requisição
// dá no mesmo que assinar uma: o que o esquema pôs antes é retirado.
//
// Digest sem realm e nonce pré-preenchidos e NTLM não têm como assinar sem a
// resposta do servidor: devolvem ErrNeedsChallenge.
func (s *Signer) Sign(req *http.Request) error {
	if err := s.scheme.sign(req); err != nil {
		return i18n.Errorf("assinar requisição (%s): %w", s.kind, err)
	}
	return nil
}

// Wrap devolve o transporte que aplica o esquema sobre base (nil usa
// http.DefaultTransport). Para os esquemas de uma ida só, ele assina um clone
// de cada requisição que passa — o que refaz a assinatura a cada salto de
// redirecionamento. Para Digest e NTLM, é onde mora a conversa com o servidor.
//
// O transporte devolvido serve a UMA execução: ele fixa como origem a da
// primeira requisição que vê, e só para ela manda a credencial.
func (s *Signer) Wrap(base http.RoundTripper, o WrapOptions) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if d, ok := s.scheme.(challenger); ok {
		return d.wrap(base, o)
	}
	return &transport{base: base, s: s, o: o, sc: scope{follow: o.FollowAuth}}
}

// Format faz o Signer aparecer em qualquer verbo do fmt só com o tipo. Os
// campos internos já não vazariam (ficam atrás de ponteiro), mas um endereço
// de memória no log não ajuda ninguém.
func (s *Signer) Format(f fmt.State, _ rune) { fmt.Fprintf(f, "auth.Signer(%s)", s.kind) }

// LogValue identifica o esquema no slog sem abrir a credencial.
func (s *Signer) LogValue() slog.Value {
	return slog.GroupValue(slog.String("type", s.kind))
}

// noAuth é o esquema de quem não autentica. Existe para que o httpclient.Runner
// tenha um caminho só: com ele, Wrap ainda entrega OnRequest, de onde sai o
// retrato do que foi enviado.
type noAuth struct{}

func (noAuth) sign(*http.Request) error { return nil }
