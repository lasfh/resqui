//go:build darwin

package tray

/*
// C puro sobre CoreFoundation, como o tratador de reabertura: a lista é a
// mesma de [NSLocale preferredLanguages], sem arrastar Objective-C para o
// pacote.
#cgo LDFLAGS: -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <string.h>

// preferredLocales escreve em buf, separadas por vírgula, as etiquetas dos
// idiomas que a pessoa ordenou nos Ajustes do Sistema, e devolve quantos
// bytes escreveu (sem o '\0'). Etiqueta que não cabe no que sobra do buffer
// encerra a lista: as primeiras são as que importam.
static int preferredLocales(char *buf, int size) {
	if (size <= 0) {
		return 0;
	}
	buf[0] = '\0';
	CFArrayRef list = CFLocaleCopyPreferredLanguages();
	if (list == NULL) {
		return 0;
	}
	int used = 0;
	CFIndex n = CFArrayGetCount(list);
	for (CFIndex i = 0; i < n; i++) {
		CFStringRef s = (CFStringRef)CFArrayGetValueAtIndex(list, i);
		char tag[64];
		if (s == NULL || !CFStringGetCString(s, tag, sizeof tag, kCFStringEncodingUTF8)) {
			continue;
		}
		int len = (int)strlen(tag);
		if (len == 0) {
			continue;
		}
		if (used + len + 2 > size) {
			break;
		}
		if (used > 0) {
			buf[used++] = ',';
		}
		memcpy(buf + used, tag, len);
		used += len;
		buf[used] = '\0';
	}
	CFRelease(list);
	return used;
}
*/
import "C"

import "strings"

// SystemLocales devolve os idiomas preferidos do macOS, na ordem dos
// Ajustes do Sistema, como etiquetas BCP 47 ("pt-BR", "en-US", "es-419").
//
// É a fonte que sobra para o indicador quando o processo não recebeu LANG
// nenhum — o caso do Resqui.app aberto pelo Finder, que não herda o ambiente
// de um terminal. Ler a preferência do sistema é o que faz o menu sair na
// língua do Mac em vez de cair sempre no português.
func SystemLocales() []string {
	var buf [1024]C.char
	n := C.preferredLocales(&buf[0], C.int(len(buf)))
	if n <= 0 {
		return nil
	}
	return strings.Split(C.GoStringN(&buf[0], n), ",")
}
