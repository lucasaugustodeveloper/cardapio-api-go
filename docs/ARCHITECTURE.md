# Arquitetura alvo em Go

## Serviço e dependências

Um único processo HTTP atende clientes públicos, participantes e equipe. PostgreSQL 17 concentra o estado compartilhado entre requisições e garante a exclusividade de visitas e a atomicidade das operações. A aplicação web consome a API e interpreta o caminho relativo `/mesa/{token}`.

A organização abaixo é uma proposta para a implementação. Usar `net/http` no transporte e `database/sql` com driver pgx para PostgreSQL permite testar handlers com `httptest` e escrever explicitamente as consultas condicionais e os bloqueios exigidos pelo domínio.

| Componente proposto | Responsabilidade |
| --- | --- |
| `cmd/api` | Carregar configuração, abrir e verificar o pool, montar dependências e rotas, iniciar e encerrar servidor e conexões. |
| `internal/httpapi` | Registrar métodos, caminhos e metadados OpenAPI, aplicar CORS e limite global, autenticar conforme a rota, decodificar entradas e serializar respostas e erros. |
| `internal/auth` | Login, famílias de refresh, identificação e gestão de membros da equipe. |
| `internal/menu` | Consultas por perfil, paginação e manutenção do catálogo. |
| `internal/orders` | Precificação, snapshots, transições, tracking e indicadores. Reutilizar as regras de criação e aprovação nos fluxos de mesa. |
| `internal/tables` | Ciclo de vida do QR, conta e sessão da visita, cestas, envios individuais, operações em lote e fechamento. |
| `internal/postgres`, `migrations/` | SQL parametrizado, transações, consultas por escopo, índices e evolução versionada do schema. |

Handlers passam o contexto da requisição e a identidade autenticada ao caso de uso. O caso de uso decide permissões de negócio, inicia a transação necessária e só devolve sucesso após o commit. O adaptador HTTP traduz erros de domínio para o envelope de referência. Uma operação composta deve passar a mesma transação aos componentes de pedidos e mesas.

## Modelo persistente

| Agregado | Relações e invariantes de armazenamento |
| --- | --- |
| Equipe | `User` tem email único e perfil. `RefreshToken` pertence a uma `RefreshTokenFamily`. Registrar uso, expiração e revogação para controlar a sessão. |
| Catálogo | `Product` exige `Category`, preço em centavos e disponibilidade. `deletedAt` preserva vínculos históricos. A FK protege a categoria enquanto houver produtos associados. |
| Mesa e visita | `DiningTable` mantém hash QR único. `TableAccount` identifica a visita. `TableOrderSession` referencia conta e mesa e mantém `revision`. Índices únicos parciais asseguram uma conta não fechada e uma sessão ativa por mesa. |
| Participação | `TableOrderParticipant` referencia a sessão e guarda credencial derivada, observação e estado. `TableOrderItem` tem chave única para participante e produto. |
| Pedido | `Order` aceita vínculos opcionais de mesa e sessão e identifica o participante no fluxo QR. Guarda totais, hash de tracking, estado, autor e perfil da aprovação e horários operacionais. `OrderItem` congela produto, nome, preço, quantidade, total de linha, participante e observação. |

Usar UUID para chaves principais, FKs para os vínculos e inteiro largo para o total final de conta. Indexar as consultas por mesa/conta, estado e data conforme os filtros do contrato. Aplicar migrations ordenadas antes de iniciar a versão que depende delas.

## Concorrência

Nas mutações de visita, bloquear primeiro a linha da mesa e depois carregar a conta e a sessão pertinentes na mesma transação. Isso também serializa o primeiro ingresso, quando ainda não existe uma linha de conta para bloquear. Validar a revisão da escrita e atualizar condicionalmente a sessão. Uma atualização sem correspondência por revisão obsoleta resulta em rollback e HTTP 409.

Transições de pedido usam o estado esperado na condição da escrita. Para pedidos vinculados à visita, coordenar mutações que afetem o total com o mesmo bloqueio de mesa usado no fechamento. Nas ações em lote, conferir o conjunto elegível e a quantidade efetivamente alterada antes do commit. Se houver conflito, desfazer o lote inteiro. O [design dos fluxos](DESIGN.md) define o que cada transação precisa preservar.

## Operação e verificação

O Compose local inicia somente PostgreSQL. O binário Go lê as variáveis descritas nas [regras](RULES.md) e atende em `0.0.0.0:3035` por padrão. `cmd/migrate` aplica explicitamente as migrations embutidas sem iniciar o servidor; `cmd/api` também aplica migrations pendentes durante o startup. O seed é um comando explícito de desenvolvimento. Para deploy, compilar o binário a partir do módulo Go com dependências fixadas, aplicar migrations e iniciar o serviço. Gerar OpenAPI a partir das rotas e dos tipos da implementação.

Separar testes de regras puras (valores, estados, períodos), testes HTTP (contratos e identidades) e integração com PostgreSQL real (constraints, migrations e corridas entre transações independentes).
