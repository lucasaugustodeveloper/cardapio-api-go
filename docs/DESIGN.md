# Fluxos e decisões de design

Os nomes dos campos e os caminhos completos de cada operação estão no [contrato HTTP, § 6](../CARDAPIO_API_PROJECT.md). As decisões abaixo conectam essas operações ao estado que o cliente observa.

## Catálogo e pedido avulso

`GET /products` aceita busca parcial por nome sem distinguir caixa, categoria, disponibilidade, exclusão e paginação a partir de 1. O limite padrão e máximo é 20. Retornar `items` e `meta` com `page`, `limit`, `totalItems` e `hasNextPage`. Aplicar o mesmo escopo de visibilidade ao detalhe e aos produtos das categorias. Público, WAITER e KITCHEN veem disponíveis e ativos. OWNER e MANAGER podem consultar indisponíveis e, ao omitir `deleted`, recebem removidos e não removidos.

Categoria exige nome não vazio e só pode ser excluída sem produtos vinculados. Produto exige categoria e preço válido. A edição exige pelo menos um campo mutável e produto não removido. A remoção preenche `deletedAt`.

`POST /orders` aceita nome de 1 a 120 caracteres e de 1 a 50 itens com quantidade de 1 a 99. Revalidar a disponibilidade, calcular linhas e total, persistir pedido e snapshots e emitir tracking na mesma operação. O pedido inicia em `PENDING_WAITRESS`, sem mesa. Cada criação é independente, sem chave de idempotência. O tracking consulta o histórico pelo ID e pelo header do pedido.

## Atendimento

| Origem | Destino | Quem pode executar |
| --- | --- | --- |
| PENDING_WAITRESS | SENT_TO_KITCHEN | OWNER, MANAGER, WAITER |
| SENT_TO_KITCHEN | PREPARING | OWNER, MANAGER, KITCHEN |
| PREPARING | READY | OWNER, MANAGER, KITCHEN |
| READY | DELIVERED | WAITER |
| PENDING_WAITRESS ou SENT_TO_KITCHEN | CANCELLED | OWNER, MANAGER, WAITER ou participante criador pela rota de cancelamento individual |

DELIVERED e CANCELLED são terminais. Registrar usuário, perfil e horário na aprovação e horários no início e conclusão do preparo. Na lista e no detalhe operacionais, WAITER só vê pendentes, KITCHEN vê enviados e em preparo, e a gestão vê todos. A autorização de transição segue a tabela acima mesmo quando o estado de origem não aparece na fila daquele perfil.

## Da entrada por QR ao envio individual

1. A gestão cria a mesa ou rotaciona o QR e recebe `menuUrl`. Rotacionar invalida o anterior. Desativar impede resolução pública. Excluir logicamente desativa a mesa e revoga o token. A listagem gerencial aceita estado ativo e intervalo de fechamento das contas.
2. Resolver o QR retorna `label`. Ao entrar com token e nome, localizar ou criar a visita sob bloqueio da mesa. Vincular o novo participante à sessão e entregar sua credencial própria.
3. A leitura da sessão mostra participantes ativos, cestas, pedidos, revisão e total da cesta, e retorna a revisão como ETag. Cada mutação envia o ETag em `If-Match`. O participante altera apenas seus itens (quantidade 1–99, observação até 500 caracteres). Produto repetido atualiza a linha da sua cesta. Observação pessoal também aceita até 500 caracteres e string vazia a limpa. Sair desativa o participante e esvazia sua cesta.
4. Ao enviar, validar participante, revisão, conta aberta, cesta e produtos. Em uma transação, criar um pedido individual com snapshots, limpar só a cesta enviada e avançar a revisão. Devolver o pedido e o token de acompanhamento. O alias `/confirm` executa o mesmo caso de uso e acrescenta `confirmed:true`.
5. Toda alteração da sessão incrementa a revisão. Com revisão antiga, retornar 409 preservando a cesta, os pedidos e a revisão corrente.

## Operação da mesa e fechamento

| Consulta | Conjunto usado |
| --- | --- |
| Pedidos operacionais da mesa | Pedidos não cancelados da conta ativa, inclusive pendentes, com total correspondente. |
| Total da conta pública e do garçom | Todos os pedidos não cancelados da visita. Usar o valor congelado após o fechamento. |
| Linhas em `orders[]` nas duas respostas de conta | Apenas pedidos não cancelados aprovados por usuário com perfil WAITER. |
| `totalsByPerson` do garçom | Agrupar consumo por ID do participante, inclusive quando duas pessoas usam o mesmo nome. |

Exemplo de aceite: uma visita tem R$ 20 aprovados por WAITER, R$ 12 aprovados por MANAGER, R$ 8 pendentes e R$ 5 cancelados. A conta totaliza 4.000 centavos e as linhas visíveis em `orders[]` somam 2.000 centavos.

A aprovação em lote seleciona todos os pendentes da conta ativa. O cancelamento em lote abrange pendentes e enviados. OWNER, MANAGER e WAITER podem executar ambos. Uma disputa sobre o conjunto selecionado desfaz toda a operação.

A solicitação exige todas as cestas ativas vazias e muda OPEN para CLOSE_REQUESTED, bloqueando novos envios. Apenas WAITER lista solicitações, consulta a conta operacional e fecha uma conta solicitada. O fechamento grava total final e garçom, encerra a sessão ativa e libera a mesa em uma transação. A credencial do participante continua permitindo consultar a conta daquela visita depois de CLOSED, mesmo que já exista outra visita.

## Indicadores

Restringir os dois resumos a OWNER e MANAGER. No resumo operacional, usar o dia corrente em `America/Sao_Paulo` por padrão. Intervalo explícito exige `from` e `to` juntos, ISO 8601 com fuso, início inclusivo e fim exclusivo. `totalOrders` considera criação no período, inclusive cancelados. Os contadores de aprovação pendente, fila da cozinha e preparo representam a fila global no instante da consulta.

Calcular em milissegundos espera por aprovação de garçom, espera entre aprovação e início do preparo e duração do preparo. Uma média sem amostras retorna `null`. O resumo de aprovações agrega por garçom e aceita filtros temporais.
