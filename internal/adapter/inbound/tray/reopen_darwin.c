#include <CoreServices/CoreServices.h>
#include "reopen_darwin.h"

// Implementado em Go, exportado por cgo.
void resquiOnReopen(void);

// O macOS envia este Apple Event quando o usuário aciona um app que já está em
// execução — clicando no ícone no Finder, no Dock ou pelo Launchpad.
static OSErr handleReopen(const AppleEvent *event, AppleEvent *reply, SRefCon refCon) {
	(void)event;
	(void)reply;
	(void)refCon;
	resquiOnReopen();
	return noErr;
}

static Boolean registered = false;

void registerReopen(void) {
	if (registered) {
		return;
	}
	registered = true;
	AEInstallEventHandler(kCoreEventClass, kAEReopenApplication,
	                      NewAEEventHandlerUPP(handleReopen), 0, false);
}
