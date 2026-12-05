# Requisitos do produto

## Objetivo

Permitir que um restaurante publique seu cardápio, receba pedidos avulsos ou de mesa e acompanhe o atendimento até a entrega e o fechamento da visita. Clientes HTTP existentes devem poder usar a API em Go com os mesmos caminhos, credenciais e resultados da implementação de 1º de dezembro de 2026. O contrato funcional completo está na [especificação, §§ 5–8](../CARDAPIO_API_PROJECT.md).

## Usuários e resultados esperados

| Usuário | Resultado |
| --- | --- |
| Cliente avulso | Consultar produtos disponíveis, fazer um pedido e acompanhar seu andamento com o token recebido. |
| Participante da mesa | Entrar pelo QR, ver a sessão compartilhada, montar e enviar sua própria cesta, cancelar seu pedido antes do preparo e consultar a conta da visita. |
| Garçom (`WAITER`) | Aprovar ou cancelar pedidos elegíveis, operar pedidos da mesa em lote, marcar entrega, atender solicitações de fechamento e conferir o consumo por participante. |
| Cozinha (`KITCHEN`) | Consultar a fila de pedidos enviados ou em preparo, iniciar o preparo e marcar o pedido como pronto. |
| Gestão (`OWNER`, `MANAGER`) | Administrar equipe, produtos, categorias e mesas, acompanhar pedidos, medir tempos de atendimento e consultar aprovações por garçom. |

## Escopo da entrega

O backend atende um restaurante. A gestão publica o cardápio e emite o caminho de acesso à mesa. A equipe entra com email e senha. Clientes acessam o catálogo sem login e usam credenciais específicas para acompanhar pedidos ou participar de uma visita. Cada envio entra na fila de aprovação. Ao terminar a visita, o participante solicita a conta e o garçom registra o fechamento.

Ficam fora do escopo frontend, geração da imagem do QR, fotos e uploads, modificadores de produtos, traduções, tags dietéticas, pagamentos, WebSocket, notificações, Redis, recuperação de senha e relatório de vendas.

## Critérios de sucesso

| ID | Cenário de aceite | Evidência esperada |
| --- | --- | --- |
| A1 | Iniciar uma instalação limpa em PostgreSQL 17 e consumir a API com o contrato de referência. | Migrations aplicadas, raiz e documentação acessíveis, comparação OpenAPI sem divergência contratual e exemplos locais executáveis. |
| A2 | Entrar, renovar e sair com um usuário da equipe. | Cookie e prazos corretos, refresh rotacionado, origem indevida rejeitada e operações administrativas protegidas pela matriz de perfis. |
| A3 | Desativar e remover um produto depois da venda. | O público deixa de encontrá-lo, a gestão consegue filtrá-lo e o histórico conserva nome e preço originais. |
| A4 | Criar um pedido avulso e conduzi-lo da aprovação à entrega. | Tracking exige token, transições obedecem ao perfil e duas transições concorrentes não aprovam o mesmo pedido duas vezes. |
| A5 | Dois participantes entrarem simultaneamente na mesma mesa e enviarem suas cestas. | Uma conta e sessão ativas, dois pedidos individuais, preservação da cesta alheia e rejeição de escrita com revisão antiga. |
| A6 | Solicitar e fechar a conta de uma visita com pedidos pendentes, aprovados e cancelados. | Total e linhas visíveis seguem suas regras próprias, homônimos são discriminados pelo ID e a próxima visita não herda consumo. |
| A7 | Consultar fila, tempos de atendimento e aprovações. | Fila global, recorte temporal correto em São Paulo, médias sem amostras retornam `null` e contagens por garçom conferem com as aprovações registradas. |

O [roadmap](../ROADMAP.md) distribui esses cenários por fase. O [plano de tarefas](TASKS.md) registra o estado da entrega.
