# Roadmap da Cardápio API em Go

O objetivo é reproduzir o comportamento da [API de referência](CARDAPIO_API_PROJECT.md). As fases abaixo indicam dependências e entregas verificáveis. O [quadro de tarefas](docs/TASKS.md) acompanha a execução pelos mesmos identificadores. Os critérios A1 a A7 estão no [PRD](docs/PRD.md).

## F0 — Definição do projeto

**Entrega documental concluída.** Registrar público, escopo, critérios de sucesso, contrato a preservar e organização proposta para o serviço. Identificar onde pedidos avulsos e de mesa compartilham regras, onde a visibilidade muda por perfil e quais operações dependem de transação. A saída desta fase é o conjunto de documentos de produto, regras, arquitetura, design, tarefas e roadmap.

## F1 — Fundação HTTP e PostgreSQL

**Depende de F0.** Criar módulo Go, ponto de entrada, configuração validada, pool PostgreSQL e Compose local para PostgreSQL 17. Introduzir o executor de migrations versionadas e uma rotina para testar a instalação em banco vazio. Cada fase funcional acrescenta suas migrations ao histórico.

Implementar roteamento sem prefixo, resposta da raiz, envelope de erro, CORS, limite global e publicação inicial do Swagger e OpenAPI. Definir a geração do contrato a partir dos handlers/tipos e ampliá-lo a cada entrega. Identificar uma versão de referência para a comparação final e registrar lacunas contratuais que precisem de exemplos reais.

**Saída verificável (A1).** Serviço inicia com configuração local válida, rejeita ambiente inválido, responde na porta esperada e disponibiliza documentação. Testes HTTP conferem origem, throttling e resposta da raiz.

## F2 — Identidade e equipe

**Depende de F1.** Migrar usuários e famílias de refresh, implementar provisionamento local de OWNER, login HS256, renovação rotativa e logout. Aplicar escopos de cookie e regras de origem. Disponibilizar listagem e criação de membros, com email único e restrição de perfis.

**Saída verificável (A2).** Executar login → refresh → logout com cookie jar. Cobrir senha inválida, expiração, uso concorrente do mesmo refresh, revogação, origem ausente, cadastro de OWNER recusado e email duplicado. Inspecionar respostas de equipe para detectar exposição de campos sensíveis.

## F3 — Catálogo

**Depende de F1 e F2.** Migrar categorias e produtos. Implementar manutenção administrativa e leitura com bearer opcional, usando os mesmos critérios de visibilidade no catálogo, no detalhe e nas categorias. Converter reais em centavos, aplicar filtros e paginação e preservar registros removidos.

**Saída verificável (A3).** Com produtos disponíveis, indisponíveis e removidos, comparar resultados públicos, operacionais e gerenciais. Exercitar última página, busca parcial, preço no limite, edição vazia e tentativa de excluir categoria vinculada. A verificação do histórico vendido ocorre em F4.

## F4 — Pedidos avulsos, atendimento e indicadores

**Depende de F2 e F3.** Migrar pedidos e linhas com snapshots. Implementar criação, token de tracking, lista/detalhe por perfil e transições individuais condicionais. Persistir eventos temporais e perfil do aprovador. Construir resumos operacional e de aprovações com fila global e recorte temporal de métricas.

**Saída verificável (A3, A4, A7).** Criar pedido, alterar preço do produto e acompanhar o valor original. Exercitar cada transição permitida e proibida, disputa de aprovação, estados terminais e overflow. Conferir métricas com dados em dois dias locais, pedido cancelado e período sem amostras.

## F5 — Mesas, visitas e cestas individuais

**Depende de F3 e F4.** Migrar mesas, contas, sessões, participantes e cestas, acrescentando os vínculos opcionais aos pedidos existentes. Implementar administração da mesa, emissão, resolução e rotação do QR. Criar ou reutilizar uma visita no ingresso, identificar cada participante e expor revisão na sessão.

Implementar atualização e remoção de itens próprios, observação, saída, envio individual, alias legado e cancelamento pelo criador. Reaproveitar a criação de snapshots de F4 dentro da transação de envio.

**Saída verificável (A5).** Dois primeiros ingressos simultâneos compartilham uma visita. O envio de uma cesta preserva a outra. Exercitar revisão antiga, produto indisponível após inclusão, acesso cruzado entre participantes, QR revogado e equivalência de `/confirm` com o envio individual.

## F6 — Operação por mesa e fechamento

**Depende de F5.** Expor pedidos da conta ativa e ações transacionais em lote. Implementar consulta da conta pública, discriminação por pessoa para o garçom, solicitação com cestas vazias e fila de solicitações. Fechar a conta sob bloqueio, registrar total final, encerrar a sessão e permitir uma nova visita na mesa.

**Saída verificável (A6).** Reproduzir o exemplo de totais do [design](docs/DESIGN.md), separar homônimos e testar aprovação parcial concorrente contra ação em lote, envio contra solicitação e dois fechamentos concorrentes. Conferir leitura pública da conta anterior após novo ingresso.

## F7 — Paridade e entrega operacional

**Depende de F1–F6.** Consolidar seed local repetível e exemplos executáveis para login, catálogo, pedido avulso, sessão QR, aprovação e fechamento. Completar documentação OpenAPI, comparar métodos, caminhos, segurança e esquemas com `/docs-json` da referência e verificar respostas com testes de contrato. Incluir os erros e headers que a descrição OpenAPI não expressar.

Preparar build do binário, aplicação de migrations e inicialização no ambiente de destino. Validar instalação limpa e atualização do banco entre fases com histórico de pedidos preservado.

**Saída verificável (A1–A7).** Executar formatação, análise estática, testes unitários, HTTP e de concorrência com PostgreSQL, além do fluxo demonstrativo ponta a ponta. Registrar resultado da comparação com a referência e resolver divergências antes de declarar equivalência.
