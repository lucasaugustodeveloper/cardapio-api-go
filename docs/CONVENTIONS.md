# Convenções Go

## Organização

- `cmd/api` monta configuração, dependências, servidor e encerramento do processo.
- `internal/httpapi` contém transporte HTTP: rotas, middleware, handlers e serialização.
- `internal/auth`, `internal/menu`, `internal/orders` e `internal/tables` contêm regras e casos de uso por domínio.
- `internal/postgres` implementa persistência PostgreSQL e consultas parametrizadas.
- `migrations/` contém mudanças de schema versionadas e ordenadas.
- Dependências apontam para dentro: domínio não importa `cmd`; persistência e transporte implementam/adaptam interfaces consumidas pelos casos de uso.

## Código e erros

- Formatar todo código com `gofmt`; nomes de arquivos em `snake_case.go` e nomes Go seguem as convenções idiomáticas.
- Passar `context.Context` como primeiro argumento em operações que possam bloquear, especialmente acesso a banco.
- Retornar erros com contexto usando `%w`; não incluir credenciais, tokens, SQL com valores ou conteúdo de exceções em mensagens públicas/logs.
- Traduzir erros de domínio para HTTP em `internal/httpapi`; não acoplar pacotes de domínio a status HTTP.
- Usar structs explícitas para entrada/saída JSON e tags `json` camelCase para o contrato público.

## SQL e testes

- Usar `database/sql`, consultas parametrizadas e `BeginTx` com o contexto da operação.
- Manter transação e bloqueios no caso de uso que coordena uma alteração de domínio; migrations registram constraints e índices necessários à concorrência.
- Testar regras puras com testes de tabela, handlers com `net/http/httptest` e invariantes SQL com PostgreSQL dedicado.
- Executar `gofmt`, `go vet ./...` e `go test ./...` antes de concluir uma entrega.
