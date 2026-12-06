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

### Provisionar o OWNER local

Defina `OWNER_NAME`, `OWNER_EMAIL` e `OWNER_PASSWORD` no ambiente e execute `go run ./cmd/provision-owner`. O comando aplica as migrations e cria o OWNER apenas se o email ainda não existir; execuções repetidas não alteram a conta existente. Ele recusa execução com `NODE_ENV=production`. Não use senhas demonstrativas em ambientes compartilhados.

## Verificações

```sh
gofmt -w ./cmd ./internal
go vet ./...
go test ./...
```

Para executar também a integração com PostgreSQL, defina `TEST_DATABASE_URL` para um banco dedicado chamado `CardapioTests` ou com sufixo `_test`; a suíte ignora essa integração quando a variável não está definida.

As verificações e critérios de entrega estão no [roadmap](ROADMAP.md) e no [quadro de tarefas](docs/TASKS.md).
