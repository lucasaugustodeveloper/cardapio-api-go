# Plano de implementação

Estado em 7 de dezembro de 2026. A documentação de planejamento, F0, F1, identidade e FASE 9 estão concluídas. Marcar uma tarefa após verificar o resultado descrito e vincular a evidência da entrega. Os critérios de saída de cada fase estão no [roadmap](../ROADMAP.md).

## F0 — Base de desenvolvimento

- [x] F0.1–F0.3 Concluir a definição documental do produto, regras, arquitetura, fluxos e plano de implementação.
- [x] F0.4 Criar módulo Go e servidor em `cmd/api` com `GET /` retornando `{"message":"Enjoy the silence...","version":"0.1.0"}`.
- [x] F0.5 Cobrir raiz e ausência de rotas demonstrativas com testes HTTP.
- [x] F0.6 Validar configuração inicial e encerramento gracioso do servidor.
- [x] F0.7 Configurar PostgreSQL 17 local, convenções, README e dependências.

## F1 — Fronteira HTTP e configuração

- [x] F1.1 Conectar inicialização à configuração, validar conexão PostgreSQL e garantir encerramento do pool.
- [x] F1.2 Fechar a fundação de persistência e domínio: escopo PostgreSQL lazy por requisição, migration inicial, conversões e limites monetários, tokens opacos com hash e relógio substituível. Aplicar e inspecionar o schema no banco dedicado `cardapio_test`.
- [x] F1.3 Implementar raiz, erros HTTP, CORS, limite global, Swagger e geração de OpenAPI. Verificar as rotas e os middlewares por HTTP.
- [ ] F1.4 Obter contrato de referência para comparação e esclarecer detalhes não definidos em texto, incluindo transporte da revisão e respostas por rota.

## F2 — Identidade

- [x] F2.1 Migrar usuários, tokens e famílias. Provisionar OWNER local e verificar unicidade de email. Evidência: [service.go](../internal/auth/service.go), [migration 002](../migrations/002_auth_email_case_insensitive_unique.sql) e [testes de integração](../internal/auth/service_integration_test.go).
- [x] F2.2 Implementar login, refresh e logout. Testar origem, cookie, rotação concorrente, prazos e revogação. Evidência: [service.go](../internal/auth/service.go), [auth.go](../internal/httpapi/auth.go) e [testes](../internal/httpapi/auth_test.go).
- [x] F2.3 Implementar identificação opcional/obrigatória e autorização por rota. Testar criação/listagem de equipe, perfis e erro de duplicidade. Evidência: [middleware e rotas de equipe](../internal/httpapi/auth.go) e [testes](../internal/httpapi/auth_test.go).

## Catálogo — entrega da FASE 4 do roadmap

- [x] Migrar categorias e produtos e testar vínculo obrigatório e exclusão de categoria com produto. Evidência: [schema inicial](../migrations/001_initial_schema.sql) e [testes de integração](../internal/menu/service_integration_test.go).
- [x] Implementar escrita administrativa, conversão monetária, disponibilidade e remoção lógica. Evidência: [serviço de catálogo](../internal/menu/service.go) e [rotas HTTP](../internal/httpapi/menu.go).
- [x] Implementar leitura de categorias e produtos, filtros e metadados de paginação. Verificar visibilidade por perfil. Evidência: [serviço de catálogo](../internal/menu/service.go), [testes HTTP](../internal/httpapi/router_test.go) e [OpenAPI](../internal/httpapi/openapi.go).

## F4 — Pedidos (FASE 5 do roadmap)

- [x] F4.1 Migrar pedidos e itens. Implementar criação pública, snapshots e tracking. Testar limites, produtos removidos e alteração posterior de preço. Evidência: [serviço e regras](../internal/orders/service.go), [testes de domínio e integração](../internal/orders/service_integration_test.go).
- [x] F4.2 Implementar fila, detalhe e transições individuais condicionais. Verificar permissões, horários e conflitos concorrentes. Evidência: [rotas](../internal/httpapi/orders.go), [serviço](../internal/orders/service.go) e [testes](../internal/orders/service_integration_test.go).
- [x] F4.3 Implementar dois resumos e testar janela de São Paulo, fila global, cancelados, médias e contagem por garçom. Evidência: [períodos e resumos](../internal/orders/period.go), [testes de período](../internal/orders/period_test.go) e [integração](../internal/orders/service_integration_test.go).

## F5 — Visitas

- [x] F5.1 Migrar mesas, contas, sessões, participantes, cestas e vínculos de pedidos. Verificar índices únicos de visita e compatibilidade com pedidos avulsos já persistidos. Evidência: `migrations/001_initial_schema.sql`, `TestEmbeddedInitialMigrationDefinesDomainSchema`, `TestApplyMigrationsOnDedicatedPostgresDatabase`.
- [x] F5.2 Implementar criação, consulta com filtros, desativação, rotação, resolução e exclusão lógica de mesa. Testar invalidação do QR. Evidência: `internal/tables/service.go`, `internal/httpapi/tables.go`, `internal/httpapi/openapi.go`, `TestTableQRLifecycleOnPostgres`, `TestResolveTableQRIsPublicAndReturnsOnlyLabel`, `TestTableAdministrationRequiresOwnerOrManager`.
- [x] F5.3 Implementar ingresso e leitura compartilhada. Testar primeiros ingressos simultâneos, escopo do token e revisão obsoleta. Evidência: `internal/tables/service.go`, `internal/httpapi/tables.go`, `TestConcurrentFirstEntriesShareOneOpenAccountAndSessionOnPostgres`, `TestSessionReadSharesActiveParticipantsAndScopesParticipantTokenOnPostgres`, `TestBasketMutationsEnforceOwnershipAndExpectedRevisionOnPostgres`.
- [x] F5.4 Implementar edição da cesta, observação e saída. Verificar limites, limpeza e isolamento entre participantes. Evidência: `internal/tables/service.go`, `internal/httpapi/tables.go`, `TestBasketMutationsEnforceOwnershipAndExpectedRevisionOnPostgres`, `TestBasketQuantityBoundariesOneAndNinetyNineAreAcceptedOnPostgres`, `TestConcurrentBasketMutationsWithSameRevisionHaveSingleWinnerOnPostgres`.
- [x] F5.5 Implementar envio individual, alias e cancelamento pelo criador. Testar rollback, cesta alheia preservada e cancelamento após início do preparo recusado. Evidência: `internal/tables/service.go`, `internal/httpapi/tables.go`, `TestSendBasketCreatesIndividualOrderSnapshotsAndPreservesOtherBasketOnPostgres`, `TestSendBasketRollsBackOrderAndKeepsBasketWhenSnapshotInsertFailsOnPostgres`, `TestSessionOrderSendAndConfirmAliasUsesParticipantTokenAndRevision`, `TestParticipantCancellationRequiresOwnerTokenAndStopsAtPreparation`.

## F6 — Contas

- [x] F6.1 Implementar consulta operacional e aprovação/cancelamento em lote. Disputar transições e verificar rollback integral em conflito. Evidência: [serviço de mesas](../internal/tables/service.go), [rotas](../internal/httpapi/tables.go), [OpenAPI](../internal/httpapi/openapi.go), `TestTableOrdersListsOnlyNonCancelledOrdersFromActiveAccountOnPostgres`, `TestBatchTransitionAccountOrdersApprovesWithAuditThenCancelsEligibleOrdersOnPostgres`, `TestConcurrentBatchTransitionAccountOrdersHasOneCompleteWinnerOnPostgres` e `TestBatchTransitionAccountOrdersRollsBackOnIntermediateDatabaseFailureOnPostgres`.
- [x] F6.2 Implementar conta pública e do garçom. Conferir filtros de linhas, totais em centavos, representação JSON segura e separação de homônimos. Evidência: [serviço de contas](../internal/tables/service.go), [rotas](../internal/httpapi/tables.go), [OpenAPI](../internal/httpapi/openapi.go), `TestTableAccountSeparatesGrandTotalVisibleOrdersAndHomonymousPeopleOnPostgres`, `TestAccountRejectsTotalOutsideSafeJSONIntegerRange`.
- [x] F6.3 Implementar solicitação, fila e fechamento por WAITER. Testar cestas não vazias, bloqueio de envio, congelamento de total e disputa de fechamento. Evidência: `TestAccountCloseRequestRequiresEmptyActiveBasketsAndPreservesClosedHistoryOnPostgres`, `TestAccountOperationsAreRestrictedToWaiter`, `TestConcurrentAccountCloseRequestAndBasketSendRemainConsistentOnPostgres`.
- [x] F6.4 Abrir nova visita na mesma mesa e verificar isolamento e consulta da conta anterior com o token correspondente. Evidência: `TestAccountCloseRequestRequiresEmptyActiveBasketsAndPreservesClosedHistoryOnPostgres`.

## F7 — Entrega (FASES 9–10 do roadmap)

- [x] F7.1 Consolidar seed repetível e executar exemplos HTTP dos fluxos completos. Evidência: `internal/seed/seed_test.go` e `TestDocumentedHTTPFlowsOnPostgres` em `internal/httpapi/examples_integration_test.go`.
- [x] F7.1a Cobrir repetibilidade do seed, credenciais locais e bloqueio em produção antes de implementá-lo. Evidência: `cmd/seed/main_test.go` e `internal/seed/seed_test.go`.
- [x] F7.1b Implementar o comando local de seed para usuário demonstrativo, catálogo e visita com pedido. Evidência: `cmd/seed/` e `internal/seed/seed.go`.
- [x] F7.1c Criar exemplos HTTP encadeados para login/cookie, catálogo, pedido/tracking, QR/cesta e fechamento da conta. Evidência: `examples/cardapio.http`.
- [ ] F7.2 Comparar OpenAPI e contratos HTTP com a referência. Resolver divergências de payload, códigos de erro, headers, permissões e visibilidade.
- [x] F7.2a Declarar esquemas OpenAPI para Bearer, cookie de refresh e tokens de tracking/participante, associados às operações correspondentes. Evidência: `internal/httpapi/openapi.go` e teste de segurança OpenAPI em `internal/httpapi/router_test.go`.
- [ ] F7.3 Executar verificações Go, testes de integração e concorrência e registrar evidência dos critérios A1–A7.
- [ ] F7.4 Validar build, migrations e inicialização do binário com instalação limpa e atualização de uma base com histórico.
