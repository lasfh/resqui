package script

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"hash"
	"strings"
	"time"
	"uuid"

	"github.com/dop251/goja"

	"github.com/lasfh/resqui/internal/domain/i18n"
	"github.com/lasfh/resqui/internal/domain/variable"
)

// Este arquivo são as funções que o bootstrap recebe em `host`: o único
// caminho pelo qual o JavaScript pede alguma coisa ao Go. Cada uma recebe e
// devolve valores simples — texto, número, ArrayBuffer — e, quando algo dá
// errado, lança um Error comum de JavaScript.

// throw devolve ao script um erro de JavaScript comum, com a mensagem no
// idioma da execução. De propósito não é vm.NewGoError: aquele pendura o erro
// de Go no objeto (`.value`), e pelo erro o script alcançaria métodos e
// campos de tipos do host.
func (ex *execution) throw(ctor goja.Value, format string, args ...any) {
	ex.throwText(ctor, i18n.T(ex.locale, format, args...))
}

// throwErr devolve ao script um erro de Go, traduzido para o idioma da
// execução — o que throw(c, "%s", err.Error()) deixaria em português.
func (ex *execution) throwErr(ctor goja.Value, err error) {
	ex.throwText(ctor, i18n.Localize(err, ex.locale))
}

// throwText lança msg como está: a mensagem já traduzida, ou a que imita
// em inglês a do Node e não se traduz (o Postman também não a traduz).
func (ex *execution) throwText(ctor goja.Value, msg string) {
	obj, err := ex.vm.New(ctor, ex.vm.ToValue(msg))
	if err != nil {
		panic(ex.vm.NewTypeError("%s", msg))
	}
	panic(obj)
}

func (ex *execution) errorf(format string, args ...any) {
	ex.throw(ex.ctorError, format, args...)
}

// hostConsole recebe uma chamada de console.* com os argumentos já
// formatados pelo JavaScript: o Go só junta, corta e guarda, e nunca precisa
// andar por um grafo de objetos do script.
func (ex *execution) hostConsole(call goja.FunctionCall) goja.Value {
	level := call.Argument(0).String()
	if level == "clear" {
		ex.out.Console = nil
		return goja.Undefined()
	}
	if len(ex.out.Console) >= maxConsoleEntries {
		return goja.Undefined()
	}
	var parts []string
	if err := ex.vm.ExportTo(call.Argument(1), &parts); err != nil {
		return goja.Undefined()
	}
	msg := strings.Join(parts, " ")
	if len(msg) > maxBytesPerEntry {
		msg = i18n.T(ex.locale, "%s… (cortado)", strings.ToValidUTF8(msg[:maxBytesPerEntry], ""))
	}
	switch level {
	case "log", "info", "warn", "error", "debug":
	default:
		level = "log"
	}
	if len(ex.out.Console) == maxConsoleEntries-1 {
		// A última vaga avisa do corte: mil linhas iguais e depois silêncio
		// pareceria um script que parou de rodar.
		level, msg = "warn", i18n.T(ex.locale, "o console deste script chegou ao limite de %d entradas; esta e as seguintes foram descartadas", maxConsoleEntries)
		ex.consoleTruncated = true
	}
	ex.out.Console = append(ex.out.Console, ConsoleEntry{Level: level, Message: msg, At: time.Now()})
	return goja.Undefined()
}

// hostSendRequest atende pm.sendRequest: a requisição roda em outra goroutine
// e a resposta volta pelo laço de eventos, como qualquer evento assíncrono.
func (ex *execution) hostSendRequest(call goja.FunctionCall) goja.Value {
	cb, ok := goja.AssertFunction(call.Argument(1))
	if !ok {
		ex.errorf("pm.sendRequest: falta o callback")
	}
	ex.sends++
	if ex.sends > maxSendRequests {
		ex.errorf("pm.sendRequest: limite de %d requisições por script excedido", maxSendRequests)
	}
	var req Request
	if err := json.Unmarshal([]byte(call.Argument(0).String()), &req); err != nil {
		ex.errorf("pm.sendRequest: a requisição não tem o formato esperado")
	}

	complete := ex.loop.startOp()
	// As falhas chegam já no idioma da execução: o erro de Send, traduzido
	// por Localize, ou uma das mensagens daqui.
	deliver := func(failure string, resp *Response) {
		complete(func() error {
			args := []goja.Value{goja.Null(), goja.Undefined(), goja.Undefined()}
			switch {
			case failure != "":
				args[0] = ex.vm.ToValue(failure)
			case resp == nil:
				args[0] = ex.vm.ToValue(i18n.T(ex.locale, "pm.sendRequest: a requisição terminou sem resposta"))
			default:
				// O corpo vai à parte, pelo mesmo motivo do contexto inicial.
				r := *resp
				body := r.Body
				r.Body = ""
				b, err := json.Marshal(r)
				if err != nil {
					args[0] = ex.vm.ToValue(i18n.T(ex.locale, "pm.sendRequest: a resposta não pôde ser entregue ao script"))
				} else {
					args[1], args[2] = ex.vm.ToValue(string(b)), ex.vm.ToValue(body)
				}
			}
			return ex.loop.call(cb, args...)
		})
	}
	if ex.eng.sender == nil {
		deliver(i18n.T(ex.locale, "pm.sendRequest não está disponível nesta execução"), nil)
		return goja.Undefined()
	}
	go func() {
		// Um pânico de quem implementa Sender, nesta goroutine, derrubaria o
		// processo: aqui não há runtime do goja por cima para segurá-lo.
		defer func() {
			if recover() != nil {
				deliver(i18n.T(ex.locale, "pm.sendRequest: falha interna ao enviar a requisição"), nil)
			}
		}()
		resp, err := ex.eng.sender.Send(ex.ctx, req)
		if err != nil {
			deliver(i18n.Localize(err, ex.locale), nil)
			return
		}
		deliver("", resp)
	}()
	return goja.Undefined()
}

// hostCookies atende pm.cookies.jar(): uma operação sobre o guarda-cookies,
// assíncrona como no Postman, que volta pelo laço de eventos.
//
// Argumentos: operação ("list", "set", "remove", "clear"), URL, um JSON com o
// que a operação precisa e o callback (erro | null, resultado em JSON).
func (ex *execution) hostCookies(call goja.FunctionCall) goja.Value {
	op, url := call.Argument(0).String(), call.Argument(1).String()
	cb, ok := goja.AssertFunction(call.Argument(3))
	if !ok {
		ex.errorf("pm.cookies.jar(): falta o callback")
	}
	ex.cookieOps++
	if ex.cookieOps > maxCookieOps {
		ex.errorf("pm.cookies.jar(): limite de %d operações por script excedido", maxCookieOps)
	}
	var args struct {
		Name   string `json:"name"`
		Cookie Cookie `json:"cookie"`
	}
	if err := json.Unmarshal([]byte(call.Argument(2).String()), &args); err != nil {
		ex.errorf("pm.cookies.jar(): os argumentos não têm o formato esperado")
	}
	switch op {
	case "list", "set", "remove", "clear":
	default:
		ex.errorf("pm.cookies.jar(): operação desconhecida")
	}

	complete := ex.loop.startOp()
	deliver := func(failure string, result any) {
		complete(func() error {
			args := []goja.Value{goja.Null(), goja.Undefined()}
			if failure != "" {
				args[0] = ex.vm.ToValue(failure)
			} else if b, err := json.Marshal(result); err != nil {
				args[0] = ex.vm.ToValue(i18n.T(ex.locale, "pm.cookies.jar(): o resultado não pôde ser entregue ao script"))
			} else {
				args[1] = ex.vm.ToValue(string(b))
			}
			return ex.loop.call(cb, args...)
		})
	}
	store := ex.eng.cookies
	if store == nil {
		deliver(i18n.T(ex.locale, "pm.cookies.jar() não está disponível nesta execução"), nil)
		return goja.Undefined()
	}
	go func() {
		defer func() {
			if recover() != nil {
				deliver(i18n.T(ex.locale, "pm.cookies.jar(): falha interna ao acessar os cookies"), nil)
			}
		}()
		var (
			result any
			err    error
		)
		switch op {
		case "list":
			var list []Cookie
			list, err = store.Cookies(ex.ctx, url)
			if list == nil {
				list = []Cookie{}
			}
			result = list
		case "set":
			err = store.Set(ex.ctx, url, args.Cookie)
		case "remove":
			err = store.Remove(ex.ctx, url, args.Name)
		case "clear":
			err = store.Clear(ex.ctx, url)
		}
		if err != nil {
			deliver(i18n.Localize(err, ex.locale), nil)
			return
		}
		deliver("", result)
	}()
	return goja.Undefined()
}

// hostExpand é o replaceIn dos escopos de variável. A substituição em si é
// variable.Expand, o mesmo algoritmo usado fora dos scripts; daqui só sai a
// consulta, que pergunta ao JavaScript (os escopos vivem lá, com os valores
// tipados e as regras de conversão) e, não havendo resposta, ao gerador de
// variáveis dinâmicas.
func (ex *execution) hostExpand(call goja.FunctionCall) goja.Value {
	getter, ok := goja.AssertFunction(call.Argument(1))
	if !ok {
		ex.errorf("replaceIn: falta a função de consulta")
	}
	lookup := func(name string) (string, bool) {
		v, err := getter(goja.Undefined(), ex.vm.ToValue(name))
		if err != nil {
			// Exceção do script (um toString próprio que lança) ou interrupção:
			// segue o caminho dela, como se a chamada fosse JavaScript puro.
			panic(err)
		}
		if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
			return v.String(), true
		}
		if strings.HasPrefix(name, "$") {
			return ex.eng.dynamic.Generate(name)
		}
		return "", false
	}
	return ex.vm.ToValue(variable.Expand(call.Argument(0).String(), lookup))
}

func (ex *execution) hostSkip(goja.FunctionCall) goja.Value {
	ex.vm.Interrupt(errSkip)
	return goja.Undefined()
}

func (ex *execution) hostUUID(goja.FunctionCall) goja.Value {
	return ex.vm.ToValue(uuid.NewV4().String())
}

// bufferSlice devolve a janela [start, start+length) de um ArrayBuffer do
// script. Bytes() entrega a fatia que o próprio runtime usa — escrever nela é
// escrever no array do script, sem cópia de ida e volta —, e por isso os
// limites são conferidos aqui: os números vêm do JavaScript.
func (ex *execution) bufferSlice(buffer, start, length goja.Value) []byte {
	ab, ok := buffer.Export().(goja.ArrayBuffer)
	if !ok {
		ex.throw(ex.ctorType, "esperava um ArrayBuffer")
	}
	data := ab.Bytes()
	i, n := start.ToInteger(), length.ToInteger()
	if i < 0 || n < 0 || i > int64(len(data)) || n > int64(len(data))-i {
		ex.throw(ex.ctorRange, "janela fora dos limites do ArrayBuffer")
	}
	return data[i : i+n]
}

// newBuffer entrega bytes ao script como um ArrayBuffer de JavaScript.
func (ex *execution) newBuffer(b []byte) goja.Value {
	if b == nil {
		b = []byte{}
	}
	return ex.vm.ToValue(ex.vm.NewArrayBuffer(b))
}

// hostRandomFill preenche uma janela de ArrayBuffer com bytes aleatórios. É a
// base de crypto.getRandomValues — e, por ela, do sorteio do crypto-js.
func (ex *execution) hostRandomFill(call goja.FunctionCall) goja.Value {
	target := ex.bufferSlice(call.Argument(0), call.Argument(1), call.Argument(2))
	if len(target) > maxRandomBytes {
		ex.throw(ex.ctorRange, "crypto.getRandomValues: no máximo %d bytes por chamada", maxRandomBytes)
	}
	_, _ = rand.Read(target) // crypto/rand não falha nas plataformas suportadas
	return goja.Undefined()
}

// unitsOf devolve as unidades UTF-16 de um valor convertido para texto.
func unitsOf(v goja.Value) []uint16 {
	s, ok := v.ToString().(goja.String)
	if !ok {
		return nil
	}
	out := make([]uint16, s.Length())
	for i := range out {
		out[i] = s.CharAt(i)
	}
	return out
}

func (ex *execution) encoding(v goja.Value) string {
	name := "utf8"
	if v != nil && !goja.IsUndefined(v) && !goja.IsNull(v) {
		name = v.String()
	}
	c := encodingName(name)
	if c == "" {
		// A mensagem do Node, em inglês como lá: scripts a comparam.
		ex.throwText(ex.ctorType, fmt.Sprintf("Unknown encoding: %s", name))
	}
	return c
}

// hostEncode converte texto em bytes: (texto, codificação) → ArrayBuffer.
func (ex *execution) hostEncode(call goja.FunctionCall) goja.Value {
	b, err := textToBytes(unitsOf(call.Argument(0)), ex.encoding(call.Argument(1)))
	if err != nil {
		ex.throwErr(ex.ctorType, err)
	}
	return ex.newBuffer(b)
}

// hostDecode converte bytes em texto: (buffer, início, tamanho, codificação,
// fatal, stripBOM) → string.
func (ex *execution) hostDecode(call goja.FunctionCall) goja.Value {
	data := ex.bufferSlice(call.Argument(0), call.Argument(1), call.Argument(2))
	units, err := bytesToText(data, ex.encoding(call.Argument(3)), call.Argument(4).ToBoolean(), call.Argument(5).ToBoolean())
	if err != nil {
		ex.throwErr(ex.ctorType, err)
	}
	return goja.StringFromUTF16(units)
}

// hostBtoa e hostAtob devolvem null quando a entrada não serve; quem lança o
// erro, com o nome que os navegadores dão a ele, é o bootstrap.
func (ex *execution) hostBtoa(call goja.FunctionCall) goja.Value {
	s, ok := binaryBtoa(unitsOf(call.Argument(0)))
	if !ok {
		return goja.Null()
	}
	return ex.vm.ToValue(s)
}

func (ex *execution) hostAtob(call goja.FunctionCall) goja.Value {
	units, ok := binaryAtob(unitsOf(call.Argument(0)))
	if !ok {
		return goja.Null()
	}
	return goja.StringFromUTF16(units)
}

// urlToJSON entrega ao bootstrap os componentes de uma URL, no formato das
// propriedades da classe URL.
func urlToJSON(u *urlParts) string {
	query, fragment := "", ""
	if u.query != nil && *u.query != "" {
		query = "?" + *u.query
	}
	if u.fragment != nil && *u.fragment != "" {
		fragment = "#" + *u.fragment
	}
	b, _ := json.Marshal(map[string]string{
		"href": u.href(), "protocol": u.scheme + ":", "username": u.user, "password": u.password,
		"host": u.hostWithPort(), "hostname": u.host, "port": u.port, "pathname": u.path,
		"search": query, "hash": fragment, "origin": u.origin(),
	})
	return string(b)
}

// hostURLParse analisa (entrada, base?) e devolve os componentes em JSON, ou
// null quando a URL não é válida.
func (ex *execution) hostURLParse(call goja.FunctionCall) goja.Value {
	var base *urlParts
	if b := call.Argument(1); !goja.IsUndefined(b) && !goja.IsNull(b) {
		var err error
		if base, err = parseURL(b.String(), nil); err != nil {
			return goja.Null()
		}
	}
	u, err := parseURL(call.Argument(0).String(), base)
	if err != nil {
		return goja.Null()
	}
	return ex.vm.ToValue(urlToJSON(u))
}

// hostURLSet aplica um setter: (href atual, componente, valor) → componentes
// em JSON. Valor que não serve deixa a URL como estava.
func (ex *execution) hostURLSet(call goja.FunctionCall) goja.Value {
	u, err := parseURL(call.Argument(0).String(), nil)
	if err != nil {
		return goja.Null()
	}
	u.set(call.Argument(1).String(), call.Argument(2).String())
	return ex.vm.ToValue(urlToJSON(u))
}

// hostXML lê um documento XML e devolve a árvore neutra em JSON. Erro de
// análise vira exceção: quem decide engolir (o xml2Json legado) ou repassar
// (xml2js) é o bootstrap.
func (ex *execution) hostXML(call goja.FunctionCall) goja.Value {
	tree, err := xmlToTree(call.Argument(0).String())
	if err != nil {
		ex.throwErr(ex.ctorError, err)
	}
	return ex.vm.ToValue(tree)
}

// hostCSV lê um texto CSV: (texto, opções em JSON) → linhas em JSON.
func (ex *execution) hostCSV(call goja.FunctionCall) goja.Value {
	var o csvOptions
	if err := json.Unmarshal([]byte(call.Argument(1).String()), &o); err != nil {
		ex.errorf("ler csv: as opções não têm o formato esperado")
	}
	rows, err := csvToJSON(call.Argument(0).String(), o)
	if err != nil {
		ex.throwErr(ex.ctorError, err)
	}
	return ex.vm.ToValue(rows)
}

// newHash devolve a função de resumo com o nome que a Web Crypto dá a ela.
// MD5 não existe em crypto.subtle; está aqui porque o mesmo caminho serve a
// quem assina requisições de APIs antigas.
func newHash(name string) func() hash.Hash {
	switch strings.ToUpper(strings.ReplaceAll(name, "-", "")) {
	case "SHA1":
		return sha1.New
	case "SHA256":
		return sha256.New
	case "SHA384":
		return sha512.New384
	case "SHA512":
		return sha512.New
	case "MD5":
		return md5.New
	}
	return nil
}

// hostDigest calcula um resumo: (algoritmo, buffer, início, tamanho) →
// ArrayBuffer. É a base de crypto.subtle.digest.
func (ex *execution) hostDigest(call goja.FunctionCall) goja.Value {
	fn := newHash(call.Argument(0).String())
	if fn == nil {
		ex.throw(ex.ctorType, "algoritmo de resumo não suportado: %s", call.Argument(0).String())
	}
	h := fn()
	h.Write(ex.bufferSlice(call.Argument(1), call.Argument(2), call.Argument(3)))
	return ex.newBuffer(h.Sum(nil))
}

// hostHMAC assina com HMAC: (algoritmo, chave, início, tamanho, dados, início,
// tamanho) → ArrayBuffer. É a base de crypto.subtle.sign e verify.
func (ex *execution) hostHMAC(call goja.FunctionCall) goja.Value {
	fn := newHash(call.Argument(0).String())
	if fn == nil {
		ex.throw(ex.ctorType, "algoritmo de resumo não suportado: %s", call.Argument(0).String())
	}
	key := ex.bufferSlice(call.Argument(1), call.Argument(2), call.Argument(3))
	mac := hmac.New(fn, key)
	mac.Write(ex.bufferSlice(call.Argument(4), call.Argument(5), call.Argument(6)))
	return ex.newBuffer(mac.Sum(nil))
}
