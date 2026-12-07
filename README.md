# Cardápio API Go

API HTTP em Go para reproduzir o contrato descrito em [CARDAPIO_API_PROJECT.md](CARDAPIO_API_PROJECT.md). A aplicação usa `net/http`; o PostgreSQL local é iniciado separadamente pelo Compose.

## Requisitos

- Go 1.27 ou posterior
- Docker Compose
- PostgreSQL 17 (Compose local incluído)

## Iniciar o PostgreSQL local

```sh
docker compose up -d postgres
```

O Compose publica o banco em `localhost:5432`, com banco, usuário e senha `cardapio`, `postgres` e `postgres`. O volume `postgres_data` preserva os dados entre reinicializações.

## Executar a API

```sh
cp .env.example .env
# Edite .env e substitua JWT_SECRET por um segredo aleatório com pelo menos 32 bytes.
go run ./cmd/api
```

Ao iniciar, a aplicação carrega as variáveis de `.env`; variáveis já definidas no ambiente têm precedência. O arquivo `.env` é local e não deve ser commitado. A API escuta em `0.0.0.0:3035` por padrão. `PORT` aceita inteiros entre 1 e 65535; `NODE_ENV` aceita `development`, `test`, `staging` ou `production` e assume `development` quando omitido. `DATABASE_URL` deve ser uma URL PostgreSQL e `JWT_SECRET` deve ter pelo menos 32 bytes. Envie `Ctrl+C` ou `SIGTERM` para encerrar o servidor.

### Desenvolvimento com Air

Com o Air instalado (`go install github.com/air-verse/air@latest`), rode `air` na raiz do repositório. Ele usa `.air.toml` para recompilar e reiniciar a API ao detectar alterações. As variáveis configuradas em `.env` também são carregadas nesse modo.

No startup, a API valida a conexão PostgreSQL e aplica as migrations SQL embutidas no binário antes de atender requisições. Em desenvolvimento, a documentação inicial fica em `/docs` e `/docs-json`. `CORS_ORIGINS` é uma lista separada por vírgulas; em produção, informe explicitamente origens HTTPS. `AUTH_COOKIE_SAME_SITE` aceita `strict`, `lax` ou `none` (este último somente em produção com origens HTTPS).

### Aplicar migrations manualmente

Depois de configurar `.env`, suba o PostgreSQL local, aplique as migrations sem iniciar o servidor e então inicie a API:

```sh
docker compose up -d postgres
go run ./cmd/migrate
go run ./cmd/api
```

O comando aplica as migrações SQL embutidas em `migrations/` uma única vez e pode ser repetido com segurança. Para aplicar em produção antes do deploy, forneça a URL de produção:

```sh
DATABASE_URL='postgres://USUARIO:SENHA@HOST:5432/BANCO?sslmode=require' go run ./cmd/migrate
```

Depois inicie a nova versão da API. O startup também verifica e aplica migrations pendentes antes de abrir o listener.

### Provisionar o OWNER local

Defina `OWNER_NAME`, `OWNER_EMAIL` e `OWNER_PASSWORD` no ambiente e execute `go run ./cmd/provision-owner`. O comando aplica as migrations e cria o OWNER apenas se o email ainda não existir; execuções repetidas não alteram a conta existente. Ele recusa execução com `NODE_ENV=production`. Não use senhas demonstrativas em ambientes compartilhados.

### Carregar dados demonstrativos locais

Com o PostgreSQL local iniciado e `NODE_ENV=development`, execute `go run ./cmd/seed`. O comando aplica as migrations e cria, de forma repetível, o usuário `demo@cardapio.local`, uma categoria e produto, uma mesa, uma sessão e um pedido demonstrativos. Ele recusa `NODE_ENV=production`.

Credenciais locais: `demo@cardapio.local` / `CardapioDemo2026!`. São previsíveis e servem somente para desenvolvimento local; nunca as use em ambientes compartilhados ou produção. As chamadas encadeadas de login, catálogo, pedido avulso, tracking, fluxo QR e fechamento da conta estão em [examples/cardapio.http](examples/cardapio.http). O cliente HTTP usa a resposta de cada requisição para preencher IDs e tokens. No fluxo QR, copie o token que aparece no fim do `menuUrl` retornado ao criar a mesa.

### Deploy e migrations

Antes de iniciar uma nova versão, aplique as migrations em uma etapa única do deploy, usando `go run ./cmd/migrate` ou o binário compilado de `cmd/migrate`. Em deploys com várias réplicas, conclua essa etapa antes de iniciar as réplicas. O startup de `cmd/api` também aplica migrations pendentes antes de abrir o listener. Faça backup e valide upgrades em uma cópia representativa do banco.

Em produção, defina `NODE_ENV=production`, `DATABASE_URL`, um `JWT_SECRET` aleatório, `CORS_ORIGINS` com as origens HTTPS exatas e `AUTH_COOKIE_SAME_SITE` (`strict`, `lax` ou `none`; `none` exige HTTPS). A API configura o cookie de refresh como `Secure` nesse ambiente. Não execute os comandos de provisionamento local ou seed em produção.

## Verificações

```sh
gofmt -w ./cmd ./internal
go vet ./...
go test ./...
```

Para executar também a integração com PostgreSQL, defina `TEST_DATABASE_URL` para um banco dedicado chamado `CardapioTests` ou com sufixo `_test`; a suíte ignora essa integração quando a variável não está definida.

As verificações e critérios de entrega estão no [roadmap](ROADMAP.md) e no [quadro de tarefas](docs/TASKS.md).
