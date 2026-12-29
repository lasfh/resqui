package curl

import (
	"maps"
	"slices"
	"strings"
)

// Tabela de opções do curl (baseada em `curl --help all` 8.7.1 em testdata,
// mais nomes legados). Conhece a aridade de todas as opções para evitar que
// argumentos de flags ignoradas (ex.: `-m 10`, `-o arq`) sejam lidos como URL.

// optionEffect é o que uma opção faz com a requisição importada.
type optionEffect int

const (
	// effectNone não muda o que é enviado: saída, diagnóstico, novas
	// tentativas, ajuste fino de TLS. Some em silêncio.
	effectNone optionEffect = iota

	// As quatro seguintes mudam por onde a conexão passa ou de onde vêm os
	// dados, e o Resqui não as reproduz: são ignoradas, mas com aviso, porque a
	// requisição importada não vai se comportar como o comando.
	warnProxy
	warnCert
	warnTarget
	warnFile

	optMethod
	optHeader
	optData          // -d, --data, --data-ascii: `@arquivo` é lido pelo curl
	optDataRaw       // --data-raw: `@` é texto
	optDataBinary    // --data-binary
	optDataURLEncode // --data-urlencode
	optJSON
	optForm       // -F: `@` e `<` leem arquivo, `;type=` é interpretado
	optFormString // --form-string: tudo é texto
	optUser
	optUserAgent
	optReferer
	optCookie
	optGet
	optHead
	optFollow
	optInsecure
	optTimeout
	optCompressed
	optBearer
	optURL
	optUpload
	optRange
	optQuery
	optBasic
	optDigest
	optNTLM
	optNegotiate
	optAnyAuth
	optAWSSigV4
	optHTTP10
	optHTTP11
	optHTTP2
	optHTTP3
	optNext
	optConfig
	optGlobOff
)

// optionSpec descreve uma opção do curl.
type optionSpec struct {
	long string
	// short é a letra da forma abreviada, ou zero quando não há.
	short byte
	// takesArg diz se a opção consome a palavra seguinte.
	takesArg bool
	effect   optionEffect
}

// handledOptions são as opções que mudam a requisição importada ou que merecem aviso.
var handledOptions = []optionSpec{
	{"request", 'X', true, optMethod},
	{"url", 0, true, optURL},
	{"header", 'H', true, optHeader},
	{"user-agent", 'A', true, optUserAgent},
	{"referer", 'e', true, optReferer},
	{"range", 'r', true, optRange},
	{"cookie", 'b', true, optCookie},
	{"data", 'd', true, optData},
	{"data-ascii", 0, true, optData},
	{"data-raw", 0, true, optDataRaw},
	{"data-binary", 0, true, optDataBinary},
	{"data-urlencode", 0, true, optDataURLEncode},
	{"json", 0, true, optJSON},
	{"form", 'F', true, optForm},
	{"form-string", 0, true, optFormString},
	{"upload-file", 'T', true, optUpload},
	{"url-query", 0, true, optQuery},
	{"get", 'G', false, optGet},
	{"head", 'I', false, optHead},
	{"user", 'u', true, optUser},
	{"basic", 0, false, optBasic},
	{"digest", 0, false, optDigest},
	{"ntlm", 0, false, optNTLM},
	{"ntlm-wb", 0, false, optNTLM},
	{"negotiate", 0, false, optNegotiate},
	{"anyauth", 0, false, optAnyAuth},
	{"aws-sigv4", 0, true, optAWSSigV4},
	{"oauth2-bearer", 0, true, optBearer},
	{"location", 'L', false, optFollow},
	{"location-trusted", 0, false, optFollow},
	{"follow", 0, false, optFollow}, // curl 8.16
	{"insecure", 'k', false, optInsecure},
	{"max-time", 'm', true, optTimeout},
	{"compressed", 0, false, optCompressed},
	{"http1.0", '0', false, optHTTP10},
	{"http1.1", 0, false, optHTTP11},
	{"http2", 0, false, optHTTP2},
	{"http2-prior-knowledge", 0, false, optHTTP2},
	{"http3", 0, false, optHTTP3},
	{"http3-only", 0, false, optHTTP3},
	{"next", ':', false, optNext},
	{"config", 'K', true, optConfig},
	{"globoff", 'g', false, optGlobOff},

	{"proxy", 'x', true, warnProxy},
	{"preproxy", 0, true, warnProxy},
	{"proxy1.0", 0, true, warnProxy},
	{"proxy-user", 'U', true, warnProxy},
	{"proxy-header", 0, true, warnProxy},
	{"proxytunnel", 'p', false, warnProxy},
	{"socks", 0, true, warnProxy}, // nome antigo de --socks5
	{"socks4", 0, true, warnProxy},
	{"socks4a", 0, true, warnProxy},
	{"socks5", 0, true, warnProxy},
	{"socks5-hostname", 0, true, warnProxy},
	{"haproxy-protocol", 0, false, warnProxy},
	{"haproxy-clientip", 0, true, warnProxy},

	{"cert", 'E', true, warnCert},
	{"key", 0, true, warnCert},
	{"cacert", 0, true, warnCert},
	{"capath", 0, true, warnCert},

	{"resolve", 0, true, warnTarget},
	{"connect-to", 0, true, warnTarget},
	{"unix-socket", 0, true, warnTarget},
	{"abstract-unix-socket", 0, true, warnTarget},
	{"interface", 0, true, warnTarget},
	{"doh-url", 0, true, warnTarget},
	{"request-target", 0, true, warnTarget},

	{"netrc", 'n', false, warnFile},
	{"netrc-file", 0, true, warnFile},
	{"netrc-optional", 0, false, warnFile},
	{"variable", 0, true, warnFile},
	{"etag-compare", 0, true, warnFile},
	{"time-cond", 'z', true, warnFile},
	{"continue-at", 'C', true, warnFile},
}

// As duas listas abaixo são as opções sem efeito na requisição: a primeira com
// argumento, a segunda sem. Cada item é o nome longo, seguido de `/letra`
// quando existe a forma curta. Estão em texto, e não na tabela de cima, porque
// delas só interessa a aridade — e duzentas linhas iguais esconderiam as
// quarenta que importam.

const silentWithArg = `
alt-svc cert-type ciphers connect-timeout cookie-jar/c create-file-mode crlfile
curves delegation dns-interface dns-ipv4-addr dns-ipv6-addr dns-servers
dump-header/D egd-file engine etag-save expect100-timeout ftp-account
ftp-alternative-to-user ftp-method ftp-port/P ftp-ssl-ccc-mode
happy-eyeballs-timeout-ms help/h hostpubmd5 hostpubsha256 hsts ipfs-gateway
keepalive-time key-type krb libcurl limit-rate local-port login-options
mail-auth mail-from mail-rcpt max-filesize max-redirs noproxy output/o
output-dir parallel-max pass pinnedpubkey proto proto-default proto-redir
proxy-cacert proxy-capath proxy-cert proxy-cert-type proxy-ciphers
proxy-crlfile proxy-key proxy-key-type proxy-pass proxy-pinnedpubkey
proxy-service-name proxy-tls13-ciphers proxy-tlsauthtype proxy-tlspassword
proxy-tlsuser pubkey quote/Q random-file rate retry retry-delay retry-max-time
sasl-authzid service-name socks5-gssapi-service speed-limit/Y speed-time/y
stderr telnet-option/t tftp-blksize tls-max tls13-ciphers tlsauthtype
tlspassword tlsuser trace trace-ascii trace-config write-out/w

ech ip-tos keepalive-cnt krb4 parallel-max-host sigalgs ssl-sessions
upload-flags vlan-priority
`

const silentNoArg = `
append/a ca-native cert-status compressed-ssh create-dirs crlf disable/q
disable-eprt disable-epsv disallow-username-in-url doh-cert-status doh-insecure
fail/f fail-early fail-with-body false-start form-escape ftp-create-dirs
ftp-pasv ftp-pret ftp-skip-pasv-ip ftp-ssl-ccc ftp-ssl-control http0.9
ignore-content-length include/i ipv4/4 ipv6/6 junk-session-cookies/j
list-only/l mail-rcpt-allowfails manual/M metalink no-alpn no-buffer/N
no-clobber no-keepalive no-npn no-progress-meter no-sessionid parallel/Z
parallel-immediate path-as-is post301 post302 post303 progress-bar/#
proxy-anyauth proxy-basic proxy-ca-native proxy-digest proxy-http2
proxy-insecure proxy-negotiate proxy-ntlm proxy-ssl-allow-beast
proxy-ssl-auto-client-cert proxy-tlsv1 raw remote-header-name/J remote-name/O
remote-name-all remote-time/R remove-on-error retry-all-errors
retry-connrefused sasl-ir show-error/S silent/s socks5-basic socks5-gssapi
socks5-gssapi-nec ssl ssl-allow-beast ssl-auto-client-cert ssl-no-revoke
ssl-reqd ssl-revoke-best-effort sslv2/2 sslv3/3 styled-output
suppress-connect-headers tcp-fastopen tcp-nodelay tftp-no-options tlsv1/1
tlsv1.0 tlsv1.1 tlsv1.2 tlsv1.3 tr-encoding trace-ids trace-time use-ascii/B
verbose/v version/V xattr

dump-ca-embed environment eprt epsv ftp-ssl ftp-ssl-reqd mptcp out-null
skip-existing tls-earlydata wdebug
`

// longOptions e shortOptions indexam a tabela inteira pelo nome e pela letra.
var longOptions, shortOptions = indexOptions()

// longOptionNames são os nomes de longOptions em ordem alfabética, para a busca
// por abreviação.
var longOptionNames = slices.Sorted(maps.Keys(longOptions))

func indexOptions() (map[string]*optionSpec, map[byte]*optionSpec) {
	all := append([]optionSpec(nil), handledOptions...)
	for _, list := range []struct {
		items    string
		takesArg bool
	}{{silentWithArg, true}, {silentNoArg, false}} {
		for _, item := range strings.Fields(list.items) {
			o := optionSpec{takesArg: list.takesArg}
			name, letter, hasLetter := strings.Cut(item, "/")
			o.long = name
			if hasLetter {
				o.short = letter[0]
			}
			all = append(all, o)
		}
	}

	longMap := make(map[string]*optionSpec, len(all))
	shortMap := make(map[byte]*optionSpec, 64)
	for i := range all {
		o := &all[i]
		longMap[o.long] = o
		if o.short != 0 {
			shortMap[o.short] = o
		}
	}
	return longMap, shortMap
}

// optionMatch é o resultado de procurar uma opção longa.
type optionMatch struct {
	spec *optionSpec
	// negated marca a forma `--no-opção`, que desliga uma opção booleana.
	negated bool
	// expanded marca a forma `--expand-opção`, em que o curl troca
	// `{{variável}}` dentro do argumento pelas variáveis dele.
	expanded bool
}

// lookupLongOption acha a opção pelo nome, sem os dois traços. Aceita o que o curl
// aceita além do nome exato: `--no-opção` nas booleanas (e a forma afirmativa
// das que já nascem com `no-`), `--expand-opção`, e — como as versões antigas
// do curl — o começo do nome, desde que só uma opção comece assim.
func lookupLongOption(name string) (optionMatch, bool) {
	if o, ok := longOptions[name]; ok {
		return optionMatch{spec: o}, true
	}
	if rest, ok := strings.CutPrefix(name, "no-"); ok {
		if o, exists := longOptions[rest]; exists && !o.takesArg {
			return optionMatch{spec: o, negated: true}, true
		}
	}
	if o, ok := longOptions["no-"+name]; ok {
		// `--buffer` é o contrário de `--no-buffer`: nenhuma das opções que
		// nascem com `no-` muda a requisição, então a negação não importa.
		return optionMatch{spec: o, negated: true}, true
	}
	if rest, ok := strings.CutPrefix(name, "expand-"); ok {
		if o, exists := longOptions[rest]; exists && o.takesArg {
			return optionMatch{spec: o, expanded: true}, true
		}
	}

	// Abreviação: vale só quando não há dúvida de qual opção é. Na lista
	// ordenada, as opções que começam com o nome ficam juntas, a partir do
	// ponto em que ele entraria: basta olhar as duas primeiras.
	if name == "" {
		return optionMatch{}, false
	}
	i, _ := slices.BinarySearch(longOptionNames, name)
	if i >= len(longOptionNames) || !strings.HasPrefix(longOptionNames[i], name) {
		return optionMatch{}, false
	}
	if i+1 < len(longOptionNames) && strings.HasPrefix(longOptionNames[i+1], name) {
		return optionMatch{}, false
	}
	return optionMatch{spec: longOptions[longOptionNames[i]]}, true
}
