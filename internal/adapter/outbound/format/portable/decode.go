package portable

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/lasfh/resqui/internal/domain/collection"
	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/mock"
	"github.com/lasfh/resqui/internal/domain/service"
)

// MaxDepth é o aninhamento máximo de pastas aceito num arquivo. Nenhuma
// coleção real chega perto; o limite existe porque o arquivo vem de fora e a
// gravação percorre a árvore por recursão.
const MaxDepth = 64

// Decode lê um arquivo no formato portátil (versões 1 a 3). Versões mais novas
// são recusadas com erro claro; arquivo sem format é aceito como versão 1.
// Services são lidos em qualquer versão para não perdê-los em silêncio (chegam
// desligados e não aprovados).
func Decode(doc []byte) (Collection, error) {
	// Options parte dos padrões: um "options" parcial — só o timeout, digamos —
	// preenche o que trouxe e deixa o resto como numa coleção nova, em vez de
	// zerar os booleanos que não vieram.
	defaults := collection.DefaultRunOptions()
	c := Collection{Options: &defaults}
	if err := json.Unmarshal(doc, &c); err != nil {
		return Collection{}, i18n.Errorf("ler a coleção do Resqui: %w", err)
	}
	if err := checkFormat(c.Format); err != nil {
		return Collection{}, err
	}
	if strings.TrimSpace(c.Name) == "" {
		return Collection{}, i18n.New("a coleção do arquivo não tem nome")
	}
	return c, nil
}

// checkFormat aceita as versões que esta versão do Resqui sabe ler.
func checkFormat(format string) error {
	if format == "" {
		return nil
	}
	num, ok := strings.CutPrefix(format, FormatPrefix)
	version, err := strconv.Atoi(num)
	if !ok || err != nil || version < 1 {
		return i18n.Errorf("formato de arquivo desconhecido: %q", format)
	}
	if version > Version {
		return i18n.Errorf("o arquivo é de uma versão mais nova do Resqui (formato %s); atualize o Resqui para importá-lo", format)
	}
	return nil
}

// Validate confere a árvore antes de ela chegar ao banco e devolve os avisos
// do que vai ser ajustado na gravação. Vale para toda origem — o arquivo do
// Resqui e o que os conversores produzem —, e o erro é sempre do conteúdo do
// arquivo: quem chama responde como entrada inválida, nunca como falha do
// servidor.
func Validate(c Collection) ([]Warning, error) {
	var warnings []Warning
	if err := validateLevel(c.Items, nil, &warnings); err != nil {
		return nil, err
	}
	if err := validateMocks(c.Mocks, c.MockSeed); err != nil {
		return nil, err
	}
	if err := validateServices(c.Services); err != nil {
		return nil, err
	}
	return warnings, nil
}

// validateServices aplica service.MockService.Validate (após saneamento),
// service.MaxServicesPerCollection e unicidade de nomes e prefixos antes da
// transação, para devolver erro claro de entrada inválida. Acima de um teto,
// recusa o arquivo inteiro em vez de truncar arquivos do servidor.
func validateServices(services []Service) error {
	if len(services) > service.MaxServicesPerCollection {
		return i18n.Errorf("o arquivo traz %d serviços; uma coleção tem no máximo %d", len(services), service.MaxServicesPerCollection)
	}
	names := make(map[string]bool, len(services))
	prefixes := make(map[string]string, len(services))
	for i, s := range services {
		svc := s.ToService().Sanitized()
		if err := svc.Validate(); err != nil {
			return i18n.Errorf("no serviço %d do arquivo (%q): %w", i+1, truncate(svc.Name), err)
		}
		if names[svc.Name] {
			return i18n.Errorf("dois serviços do arquivo se chamam %q", svc.Name)
		}
		names[svc.Name] = true
		if other, ok := prefixes[svc.PathPrefix]; ok {
			return i18n.Errorf("os serviços %q e %q do arquivo atendem o mesmo prefixo %q", other, svc.Name, svc.PathPrefix)
		}
		prefixes[svc.PathPrefix] = svc.Name
	}
	return nil
}

// ServiceWarnings devolve um aviso por serviço já validado: ele chega desligado
// e não aprovado, e avisa quando há variáveis secretas vazias. Fica fora de
// Validate porque só interessa a quem grava e sobe serviços.
func ServiceWarnings(services []Service) []Warning {
	var out []Warning
	for _, s := range services {
		name := strings.TrimSpace(s.Name)
		empty := 0
		for _, e := range s.Env {
			if e.Secret && e.Value == "" {
				empty++
			}
		}
		// Uma frase inteira para cada caso, e não um pedaço colado: a ordem
		// muda de uma língua para outra.
		msg := i18n.Errorf("O serviço %q chegou desligado: confira o que ele roda e aprove-o antes de ligar.", name)
		if empty > 0 {
			msg = i18n.Errorf("O serviço %q chegou desligado, com %d variável(is) secreta(s) sem valor: preencha-as, confira o que ele roda e aprove-o antes de ligar.", name, empty)
		}
		out = append(out, NewWarning(CodeServiceNeedsApproval, "", msg))
	}
	return out
}

// truncate corta o valor do arquivo que volta numa mensagem de erro: um nome de
// megabytes iria inteiro para a tela e para o log.
func truncate(s string) string {
	const limit = 64
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit]) + "…"
}

// validateMocks aplica aos mocks do arquivo as regras do mock gravado pela
// interface: tipo conhecido, nome obrigatório e sem repetição, código por mock
// e somado, e estado inicial que seja JSON de objeto. Um arquivo acima deles é
// recusado inteiro, e não cortado: código pela metade não é um mock que
// funcione pior, é outro.
func validateMocks(mocks []Mock, seed string) error {
	total := 0
	names := make(map[string]bool, len(mocks))
	for _, m := range mocks {
		ent := m.ToMock().Sanitized()
		if err := ent.Validate(); err != nil {
			return i18n.Errorf("no mock %q: %w", truncate(ent.Name), err)
		}
		if names[ent.Name] {
			return i18n.Errorf("dois mocks do arquivo se chamam %q", ent.Name)
		}
		names[ent.Name] = true
		if m.Kind == mock.MockKindCode {
			total += len(m.Code)
		}
	}
	if err := mock.ValidateMockCodeTotal(total); err != nil {
		return err
	}
	return mock.ValidateMockSeed(seed)
}

func validateLevel(items []Node, parents []string, warnings *[]Warning) error {
	if len(parents) >= MaxDepth {
		return i18n.Errorf("a árvore do arquivo passa de %d níveis de pastas", MaxDepth)
	}
	for _, item := range items {
		// A capacidade cortada obriga o append a copiar: irmãos não podem
		// dividir o mesmo arranjo de nomes.
		names := append(parents[:len(parents):len(parents)], item.Name)
		path := JoinPath(names...)
		switch item.Type {
		case TypeFolder:
			if err := validateLevel(item.Children, names, warnings); err != nil {
				return err
			}
		case TypeRequest:
			if warning, ok := examplesWarning(item.Examples, path); ok {
				*warnings = append(*warnings, warning)
			}
		default:
			return i18n.Errorf("tipo de item desconhecido em %q: %q", path, item.Type)
		}
	}
	return nil
}

// examplesWarning avisa quando os exemplos de uma requisição passam do que o
// modelo guarda; o corte em si é de collection.Request.Normalize.
func examplesWarning(examples []collection.Example, path string) (Warning, bool) {
	oversized := 0
	for _, e := range examples {
		if len(e.Body) > collection.MaxExampleBodyBytes {
			oversized++
		}
	}
	if len(examples) <= collection.MaxExamples && oversized == 0 {
		return Warning{}, false
	}
	// Uma frase inteira para cada combinação, e não pedaços unidos por " e ":
	// a ordem e a conjunção mudam de uma língua para outra.
	var msg error
	maxKiB := collection.MaxExampleBodyBytes >> 10
	switch {
	case len(examples) > collection.MaxExamples && oversized > 0:
		msg = i18n.Errorf("Em %q, só os primeiros %d de %d exemplos foram guardados e %d corpo(s) de exemplo foram cortados em %d KiB.",
			path, collection.MaxExamples, len(examples), oversized, maxKiB)
	case len(examples) > collection.MaxExamples:
		msg = i18n.Errorf("Em %q, só os primeiros %d de %d exemplos foram guardados.", path, collection.MaxExamples, len(examples))
	default:
		msg = i18n.Errorf("Em %q, %d corpo(s) de exemplo foram cortados em %d KiB.", path, oversized, maxKiB)
	}
	return NewWarning(CodeExamplesTruncated, path, msg), true
}
