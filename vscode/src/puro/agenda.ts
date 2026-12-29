// Ritmo dos envios de um documento para o servidor.
//
// Cada tecla no editor muda o documento; mandar um PUT por tecla
// sobrecarregaria o servidor e, pior, PUTs concorrentes podem terminar fora
// de ordem e deixar na tela uma versão velha. Daí as duas peças: um adiador
// (espera a pessoa parar de digitar) e um serializador (no máximo um envio em
// voo; o que chegar no meio é guardado e só o mais recente vai depois).

/** Adiador chama a função depois de um intervalo sem novos pedidos. */
export class Adiador {
  private relogio: NodeJS.Timeout | undefined;
  private descartado = false;

  constructor(
    private readonly ms: number,
    private readonly f: () => void,
  ) {}

  /**
   * pedir reinicia a espera. Depois do dispose não agenda nada: quem pede
   * pode ser uma rodada que estava em andamento quando o dono foi descartado
   * (a leitura estável reagenda pelo adiador), e o relógio sobreviveria a ele.
   */
  pedir(): void {
    if (this.descartado) return;
    clearTimeout(this.relogio);
    this.relogio = setTimeout(() => {
      this.relogio = undefined;
      this.f();
    }, this.ms);
  }

  /** pendente diz se há uma chamada agendada. */
  get pendente(): boolean {
    return this.relogio !== undefined;
  }

  /** dispose cancela a chamada agendada e as que viriam. */
  dispose(): void {
    this.descartado = true;
    clearTimeout(this.relogio);
    this.relogio = undefined;
  }
}

/**
 * Serializador executa uma tarefa por vez. Pedido feito com uma tarefa em
 * andamento não empilha: marca que é preciso rodar de novo, e a nova rodada
 * lê o estado mais recente (a tarefa busca o conteúdo na hora em que roda).
 */
export class Serializador {
  private emAndamento: Promise<void> | undefined;
  private repetir = false;

  constructor(private readonly tarefa: () => Promise<void>) {}

  /** pedir roda a tarefa agora ou logo depois da atual; resolve quando o estado pedido foi enviado. */
  pedir(): Promise<void> {
    if (this.emAndamento) {
      this.repetir = true;
      return this.emAndamento;
    }
    this.emAndamento = this.rodar().finally(() => {
      this.emAndamento = undefined;
    });
    return this.emAndamento;
  }

  /** ocioso resolve quando não há tarefa em andamento. */
  async ocioso(): Promise<void> {
    while (this.emAndamento) await this.emAndamento.catch(() => undefined);
  }

  private async rodar(): Promise<void> {
    do {
      this.repetir = false;
      try {
        await this.tarefa();
      } catch {
        // A tarefa trata e mostra os próprios erros; aqui só se garante que
        // uma falha não trave as rodadas seguintes.
      }
    } while (this.repetir);
  }
}

/**
 * Fila roda tarefas uma de cada vez, na ordem em que chegaram, e devolve o
 * resultado de cada uma. É o que o Serializador não faz: ele junta pedidos
 * (só o estado mais recente importa), e uma ação que a pessoa pediu — "abrir
 * documento de API" — precisa do próprio resultado e não pode ser engolida
 * por um envio de fundo que estava em voo, nem correr junto com ele.
 */
export class Fila {
  private ultima: Promise<unknown> = Promise.resolve();
  private pendentes = 0;

  /** rodar põe a tarefa no fim da fila; a promessa é a da própria tarefa. */
  rodar<T>(tarefa: () => Promise<T>): Promise<T> {
    this.pendentes++;
    const vez = this.ultima.then(tarefa).finally(() => {
      this.pendentes--;
    });
    // A falha de uma tarefa é de quem a pediu; a fila segue para a próxima.
    this.ultima = vez.catch(() => undefined);
    return vez;
  }

  /** ocupada diz se há tarefa rodando ou esperando a vez. */
  get ocupada(): boolean {
    return this.pendentes > 0;
  }
}
