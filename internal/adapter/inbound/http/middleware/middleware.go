// Package middleware tem os middlewares da API: o que todo pedido atravessa
// antes de chegar a uma rota — o idioma, as três defesas do acesso e o log.
//
// O resqui é um cliente HTTP: por construção ele faz requisições para onde o
// usuário mandar, inclusive para serviços que só a máquina dele enxerga. Isso
// é a função da ferramenta, mas torna o acesso à API algo que precisa ser
// restrito — senão qualquer página aberta no navegador, ou qualquer um na mesma
// rede, usa o resqui como ponte para dentro.
//
// A defesa tem três camadas: um token em header próprio, verificação do Host
// contra DNS rebinding, e CORS restrito às origens de desenvolvimento.
//
// # A ordem
//
// Cada middleware é uma função solta, que recebe só o que usa. Quem os
// compõe é o servidor, sempre nesta ordem, de fora para dentro:
//
//	Locale(HostCheck(hosts)(SecurityHeaders(CORS(dev)(AuthWithSessions(token, sessions)(Logging(log)(mux))))))
//
// O lugar de cada um tem motivo:
//
//  1. Locale — primeiro o idioma: as recusas das camadas seguintes já saem
//     nele;
//  2. HostCheck — depois o Host: o nome que não é daqui é recusado (421) antes
//     de qualquer outra coisa, e essa recusa sai sem os cabeçalhos da camada
//     seguinte;
//  3. SecurityHeaders — os cabeçalhos de toda resposta que passou do Host,
//     inclusive as recusas de dentro;
//  4. CORS — depois a origem: é quem responde todo OPTIONS, e por isso o
//     preflight nunca chega a pedir token;
//  5. AuthWithSessions — depois o token/sessão, só nas rotas de /api/;
//  6. Logging — por último: só registra o pedido que passou pelas defesas.
//
// A ordem é comportamento da API, e não detalhe de montagem: trocar duas
// camadas muda o status, os cabeçalhos ou o idioma de uma recusa.
//
// # Fora da cadeia
//
// ReadOnly não é de todo pedido: é o envoltório das rotas que escrevem
// na árvore de uma coleção, posto em volta do handler de cada uma, no
// registro das rotas. Fica por dentro de todas as camadas acima.
package middleware
