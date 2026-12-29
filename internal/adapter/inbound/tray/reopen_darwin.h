#ifndef RESQUI_REOPEN_H
#define RESQUI_REOPEN_H

// Registra o tratador do Apple Event de reabertura. Chamar mais de uma vez não
// tem efeito além do primeiro registro.
void registerReopen(void);

#endif
