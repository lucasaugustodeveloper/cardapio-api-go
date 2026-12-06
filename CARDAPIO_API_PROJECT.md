# Cardápio API

## Especificação para reprodução em outra stack

Este documento é uma especificação autossuficiente do comportamento implementado em 1º de dezembro de 2026. Os requisitos descritos aqui definem o que deve ser reproduzido. Recursos listados ao final como ausentes não fazem parte da implementação atual.

## 1. Propósito e escopo

Backend HTTP para um restaurante: expõe cardápio público, aceita pedidos avulsos e pedidos individuais de participantes em uma mesa identificada por token QR, permite que a equipe conduza os pedidos da aprovação à entrega e controla a conta da mesa até o fechamento. Não há pagamento online. O código gera o **token e o caminho** `/mesa/{token}` para cada mesa; a interface web e a imagem do QR Code pertencem a outro sistema.

O serviço é uma API NestJS 12 em TypeScript/ESM, com Prisma 7 e PostgreSQL. Usa `class-validator` para entradas, autenticação JWT, cookies de renovação, políticas por perfil, Swagger e limite global de 100 requisições por 60 segundos. A API não tem prefixo `/api`; escuta em `0.0.0.0:3035` por padrão. `GET /` responde `200` com `{"message":"Enjoy the silence...","version":"0.1.0"}`.

## 2. Instalação e configuração local

Pré-requisitos da implementação de referência: Node.js compatível com NestJS 12, pnpm/Corepack, Docker Compose para PostgreSQL 17 e OpenSSL. Uma réplica em outra stack pode usar ferramentas equivalentes.

```bash
corepack enable
pnpm install
docker compose up -d postgres
crie um arquivo `.env` com as variáveis abaixo
openssl rand -base64 32          # coloque o resultado em JWT_SECRET no .env
pnpm exec prisma generate
pnpm exec prisma migrate deploy
pnpm run start:dev
```

Para desenvolvimento local, configure PostgreSQL em `localhost:5432`, banco `cardapio`, usuário e senha `postgres`. A aplicação exige `DATABASE_URL` e `JWT_SECRET` com **mínimo de 32 bytes**. Para criar dados de demonstração após aplicar as migrations, execute `pnpm db:seed`. Esse seed é repetível, usa credenciais previsíveis e deve ficar restrito ao ambiente local. Arquivos `.env` contêm configuração local e não devem ser publicados.

| Variável | Função | Padrão / exigência |
| --- | --- | --- |
| `DATABASE_URL` | Conexão PostgreSQL usada pelo Prisma | Obrigatória |
| `JWT_SECRET` | Assinatura dos access tokens HS256 | Obrigatória, mínimo 32 bytes |
| `PORT` | Porta HTTP | `3035`, inteiro de 1 a 65535 |
| `NODE_ENV` | Ativa cookie `Secure` em produção | `development` local; `production` no servidor |
| `CORS_ORIGINS` | Lista de origens HTTP(S) separadas por vírgula | `http://localhost:5173` em desenvolvimento; obrigatória em produção |
| `AUTH_COOKIE_SAME_SITE` | Política do cookie de refresh | `strict`; `none` somente em produção com HTTPS |

Cada entrada em `CORS_ORIGINS` deve ser uma origem exata, sem caminho ou barra final. CORS aceita credenciais e os headers `Authorization`, `X-Order-Tracking-Token` e `X-Table-Participant-Token`. `POST /auth/refresh` e `POST /auth/logout` exigem um header `Origin` presente na lista permitida. Em produção, o cookie de refresh é `Secure`; para frontend e API em sites distintos, `SameSite=none` pode ser necessário. Em domínios sob o mesmo site, `strict` é a configuração preferida pelo projeto.

O Swagger está em `GET /docs` e o documento OpenAPI em `GET /docs-json`.

## 3. Comandos disponíveis

| Comando | Efeito |
| --- | --- |
| `pnpm run start` | Inicia pelo Nest CLI |
| `pnpm run start:dev` | Inicia com recarga automática |
| `pnpm run start:debug` | Inicia em modo debug com recarga |
| `pnpm run build` | Compila para `dist/` |
| `pnpm run start:prod` | Executa `dist/main` |
| `pnpm run deploy` | Executa o comando de deploy do Nest CLI |
| `pnpm db:seed` | Gera o Prisma Client e executa o seed local |
| `pnpm exec prisma generate` | Gera o cliente de acesso ao banco |
| `pnpm exec prisma migrate deploy` | Aplica as migrations existentes |
| `pnpm run lint` | Executa Oxlint com análise de tipos nos fontes e testes |
| `pnpm run format` | Formata arquivos TypeScript de aplicação e testes com Prettier |
| `pnpm test` / `pnpm run test:watch` | Testes Vitest uma vez / em observação |
| `pnpm run test:cov` | Testes com cobertura |
| `pnpm run test:e2e` | Testes de integração HTTP com configuração própria |
| `pnpm run test:debug` | Vitest com depurador |

O deploy de referência no Render instala dependências com lockfile, gera o cliente de banco, aplica migrations, compila e executa `start:prod`. Configure as variáveis de ambiente no serviço. O Docker Compose local sobe apenas PostgreSQL 17; a API é iniciada separadamente.

## 4. Componentes funcionais

Uma implementação equivalente deve conter os seguintes componentes, independentemente da linguagem ou da organização física do código:

| Componente | Responsabilidade |
| --- | --- |
| Inicialização e configuração | Validar ambiente, abrir conexão PostgreSQL, expor HTTP, configurar CORS, validação de entrada, documentação OpenAPI e limite de requisições |
| Autenticação e autorização | Login, access tokens, refresh rotativo, logout, identificação do usuário e controle por perfil |
| Administração do cardápio | Categorias, produtos, disponibilidade, paginação e remoção lógica |
| Pedidos | Criação pública, snapshots de preço, acompanhamento, transições de estado e indicadores operacionais |
| Mesas e sessões | Credenciais QR, visitas, participantes, cestas individuais e envio de pedidos individuais |
| Contas de mesa | Solicitação e fechamento por garçom, totais e discriminação por participante |
| Persistência | Entidades relacionais, índices, unicidade, transações, locks e histórico de alterações |
| Testes e exemplos | Testes unitários e de integração para regras, permissões, concorrência e contratos HTTP; exemplos executáveis de chamadas |

## 5. Modelo de dados que outra stack deve preservar

Todos os IDs principais são UUIDs. A tabela abaixo especifica as entidades, relações e restrições necessárias.

| Entidade | Campos e relações essenciais |
| --- | --- |
| `User` | Nome, email único, hash de senha, perfil `OWNER`/`MANAGER`/`WAITER`/`KITCHEN`; registra aprovações e fechamentos |
| `RefreshToken`, `RefreshTokenFamily` | Rotação, expiração, uso e revogação de sessões |
| `Category` | Nome e produtos; exclusão é impedida enquanto houver produtos vinculados |
| `Product` | Nome, descrição opcional, preço em **centavos inteiros**, disponibilidade, categoria obrigatória e `deletedAt` para remoção lógica |
| `DiningTable` | Rótulo, estado ativo e hash único do token QR; exclusão lógica desativa e revoga o token |
| `TableAccount` | Conta de uma visita; estados `OPEN`, `CLOSE_REQUESTED`, `CLOSED`; uma conta ativa por mesa; total final e garçom do fechamento |
| `TableOrderSession` | Sessão compartilhada ligada à conta e mesa; uma sessão ativa por mesa; `revision` para concorrência |
| `TableOrderParticipant` | Nome, observação, hash de token próprio, estado ativo, cesta e pedidos individuais |
| `TableOrderItem` | Produto, quantidade e observação na cesta; único por participante + produto |
| `Order` | Cliente/participante, mesa/sessão opcionais, estado, subtotal/total em centavos, hash do token de acompanhamento, responsável e horários da aprovação/preparo |
| `OrderItem` | Quantidade e **snapshots** de nome, preço, total de linha, participante e observação no momento do envio |

Preços de entrada e saída do cadastro de produtos são em reais (`price`, até duas casas, maior que zero); persistência, pedidos e contas usam inteiros `*Cents`. O limite por produto e pedido é `2.147.483.647` centavos. Totais de conta usam inteiro largo no banco e só são convertidos para número JSON se forem seguros. Alterações posteriores no produto não modificam os snapshots de pedidos existentes.

Tokens QR, de participante e de acompanhamento são aleatórios, retornados em texto somente na emissão, e persistidos como SHA-256. O caminho `/mesa/{token}` retornado ao criar/rotacionar mesa é relativo ao **frontend**; não há rota `/mesa/...` nesta API.

## 6. Contrato HTTP

As rotas abaixo não usam prefixo. `Bearer` significa `Authorization: Bearer <accessToken>`; `participante` significa `X-Table-Participant-Token`; `acompanhamento` significa `X-Order-Tracking-Token`. Os corpos de erro seguem o formato padrão Nest (`statusCode`, `message`, `error`), às vezes com `code` ou `unavailableProductIds`. Entradas inválidas retornam 400; credencial inválida, 401/404 conforme rota; perfil proibido, 403; conflito de estado/concorrência, 409; total fora da faixa, 422.

### Autenticação e equipe

| Método e rota | Acesso | Entrada / resultado |
| --- | --- | --- |
| `POST /auth/login` | Público | `{email,password}` → `{accessToken,tokenType:"Bearer",expiresIn,role}` e cookie `refresh_token` |
| `POST /auth/refresh` | Cookie + Origin permitido | Rotaciona refresh, retorna novo access token e role |
| `POST /auth/logout` | Origin permitido | Revoga refresh quando presente, limpa cookie; 204 |
| `GET /team-members` | OWNER, MANAGER | Lista `MANAGER`, `WAITER`, `KITCHEN`; sem hashes de senha |
| `POST /team-members` | OWNER, MANAGER | `{name,email,password,role}`; role não pode ser OWNER; email duplicado → 409 `EMAIL_ALREADY_IN_USE` |

Access token dura 15 minutos. Refresh tem janela de 7 dias e limite absoluto de 30 dias. O cookie é HttpOnly, caminho `/auth`, `SameSite` configurável. Login exige senha de 12 a 128 caracteres; cadastro de equipe também. O usuário OWNER inicial é criado pelo seed ou por provisionamento externo, não por endpoint público.

### Cardápio

| Método e rota | Acesso | Entrada / resultado |
| --- | --- | --- |
| `GET /categories`, `GET /categories/:id` | Público; bearer opcional | Categoria com produtos; público e equipe operacional veem só produtos disponíveis e ativos |
| `POST /categories`, `PUT /categories/:id`, `DELETE /categories/:id` | OWNER, MANAGER | `{name}` não vazio; exclusão com produto vinculado → 409 |
| `GET /products` | Público; bearer opcional | Filtros `name`, `categoryId`, `available`, `deleted`, `page`, `limit`; resposta `{items,meta:{page,limit,totalItems,hasNextPage}}` |
| `GET /products/:id` | Público; bearer opcional | Produto e categoria; produto indisponível/removido é invisível ao público |
| `POST /products` | OWNER, MANAGER | `{name,description?,price,available?,categoryId}` |
| `PUT /products/:id` | OWNER, MANAGER | Pelo menos um campo mutável; não atualiza produto removido |
| `DELETE /products/:id` | OWNER, MANAGER | Marca `deletedAt`; preserva pedidos históricos |

Busca por nome é parcial e ignora caixa. Paginação começa em 1, limite padrão e máximo 20. OWNER/MANAGER podem consultar indisponíveis e usar `deleted=true/false`; omitir `deleted` mostra ambos. Outros perfis veem apenas produtos disponíveis e não removidos. Um pedido não pode ser enviado com produto indisponível/removido.

### Pedido avulso e operação

| Método e rota | Acesso | Entrada / resultado |
| --- | --- | --- |
| `POST /orders` | Público | `{customerName,items:[{productId,quantity}]}` → pedido `PENDING_WAITRESS` e `trackingToken` |
| `GET /orders/:id/tracking` | Token de acompanhamento | Status, data, total e linhas com preços congelados |
| `POST /orders/:id/participant-cancellation` | Token do participante criador | Cancela seu pedido QR antes de `PREPARING` |
| `GET /orders`, `GET /orders/:id` | Bearer, todos os perfis | Visão por perfil: WAITER só pendentes; KITCHEN só enviados/preparando; OWNER/MANAGER todos |
| `PATCH /orders/:id/status` | Bearer, todos os perfis | `{status}` conforme matriz abaixo; atualiza **um** pedido |
| `GET /orders/summary` | OWNER, MANAGER | Fila atual e métricas do período; `from` e `to` opcionais, sempre em par |
| `GET /orders/approvals/summary` | OWNER, MANAGER | Contagem de aprovações por garçom; filtros opcionais `from`, `to` |

O pedido avulso exige nome de 1 a 120 caracteres e 1 a 50 itens, cada quantidade de 1 a 99. Cria snapshots de preço e nome, sem vinculação a mesa. `trackingToken` é necessário para consulta pública; um ID isolado não basta. Não há chave de idempotência para criação.

| Estado atual → destino | Perfis permitidos |
| --- | --- |
| `PENDING_WAITRESS` → `SENT_TO_KITCHEN` | OWNER, MANAGER, WAITER |
| `SENT_TO_KITCHEN` → `PREPARING` | OWNER, MANAGER, KITCHEN |
| `PREPARING` → `READY` | OWNER, MANAGER, KITCHEN |
| `READY` → `DELIVERED` | WAITER |
| `PENDING_WAITRESS` ou `SENT_TO_KITCHEN` → `CANCELLED` | OWNER, MANAGER, WAITER; ou participante dono do pedido QR |

Os estados `DELIVERED` e `CANCELLED` são terminais. A aprovação registra usuário, perfil e horário; início de preparo e conclusão registram horários. Atualizações condicionais pelo estado atual impedem transições concorrentes indevidas.

O resumo operacional considera por padrão o dia atual em `America/Sao_Paulo`; `from` é inclusivo e `to` exclusivo, ambos ISO 8601 com fuso explícito. Contagens da fila (`pendingApprovalCount`, `waitingForPreparationCount`, `preparingCount`) são globais e **não** filtradas pelo período. `totalOrders` conta pedidos criados no período, inclusive cancelados. As três médias em milissegundos medem espera por aprovação de garçom, fila da cozinha e preparo; retornam `null` sem amostras.

### Mesas, sessões e conta

| Método e rota | Acesso | Entrada / resultado |
| --- | --- | --- |
| `GET /tables/resolve/:token` | Público | `{label}` se token QR aponta para mesa ativa |
| `GET /tables` | OWNER, MANAGER | Lista mesas não excluídas; filtros `active`, `from`, `to` (fechamento de conta) |
| `POST /tables` | OWNER, MANAGER | `{label}` → mesa e `menuUrl` com token QR novo |
| `PATCH /tables/:id/deactivate` | OWNER, MANAGER | Desativa mesa |
| `PATCH /tables/:id/qr-token` | OWNER, MANAGER | Revoga token anterior e retorna `menuUrl` novo |
| `DELETE /tables/:id` | OWNER, MANAGER | Exclusão lógica: desativa e revoga token; 204 |
| `POST /table-order-sessions` | Público com token QR | `{tableToken,name}` → sessão, `participantId`, `participantToken` |
| `GET /table-order-sessions/:sessionId` | Token do participante | Visão da sessão, participantes ativos, cestas, pedidos, revisão e total da cesta |
| `POST /table-order-sessions/:sessionId/items` | Token do participante | `{productId,quantity,observation?}`; insere/atualiza **sua** cesta |
| `PUT /table-order-sessions/:sessionId/participants/me/observation` | Token do participante | `{observation}`; string vazia limpa observação |
| `DELETE /table-order-sessions/:sessionId/items/:itemId` | Token do participante | Remove item da própria cesta |
| `POST /table-order-sessions/:sessionId/leave` | Token do participante | Desativa participante e limpa sua cesta |
| `POST /table-order-sessions/:sessionId/orders` | Token do participante | Transforma só sua cesta em pedido individual, limpa a cesta, retorna pedido e tracking token |
| `POST /table-order-sessions/:sessionId/confirm` | Token do participante | Alias legado do envio individual; acrescenta `confirmed:true` |
| `GET /table-order-sessions/:sessionId/account` | Token do participante | Conta pública da visita, mesmo após fechamento |
| `POST /table-order-sessions/:sessionId/close-request` | Token do participante | Solicita fechamento após esvaziar todas as cestas ativas |
| `GET /tables/:tableId/orders` | OWNER, MANAGER, WAITER | Pedidos não cancelados da conta ativa, inclusive pendentes; total correspondente |
| `POST /tables/:tableId/orders/send-to-kitchen` | OWNER, MANAGER, WAITER | Aprova em lote todos os pendentes da conta ativa |
| `POST /tables/:tableId/orders/cancel` | OWNER, MANAGER, WAITER | Cancela em lote todos em `PENDING_WAITRESS` ou `SENT_TO_KITCHEN` |
| `GET /tables/account-close-requests` | WAITER | Lista contas que aguardam fechamento |
| `GET /tables/:tableId/account` | WAITER | Conta ativa e valores discriminados por pessoa |
| `POST /tables/:tableId/account/close` | WAITER | Fecha conta solicitada, congela total, libera mesa para visita futura |

O primeiro participante que entra por QR cria uma conta `OPEN` e uma sessão ativa; outros entram na mesma sessão. Cada participante tem token próprio e só altera sua cesta. A sessão mostra as cestas dos participantes ativos, mas **cada envio gera um pedido separado**; ninguém precisa confirmar a cesta dos demais. Quantidade por item: 1 a 99; observação por item e por participante: até 500 caracteres. A leitura retorna `ETag: "{revision}"`; toda mutação envia esse valor em `If-Match` e incrementa `revision`. Uma escrita concorrente com revisão antiga recebe 409 sem alterar a sessão.

A conta soma todos os pedidos da visita que não foram cancelados, inclusive os ainda pendentes. Nas respostas de conta (`/account` público e do garçom), `orders[]` exibe **somente pedidos aprovados por usuário com perfil WAITER** e não cancelados; o total pode, portanto, superar a soma dos itens visíveis. `totalsByPerson` na visão do garçom usa o ID do participante para separar pessoas com o mesmo nome. O pedido de fechamento exige todas as cestas ativas vazias, passa a conta para `CLOSE_REQUESTED` e bloqueia novos envios. Apenas WAITER fecha; o total final é congelado, sem registrar pagamento. As operações em lote são transacionais: uma mudança concorrente impede atualização parcial.

## 7. Exemplos de uso local

Após executar o seed de demonstração, o usuário local é `admin@example.com` / `CardapioDemo2026!`, o token QR é `mesa-demo-token-2026`, o token do participante é `participante-demo-token-2026` e o token do pedido de exemplo é `pedido-demo-token-2026`. Use essas credenciais somente em desenvolvimento. Um seed equivalente pode criar os mesmos dados ou dados com identificadores diferentes, desde que permita executar os fluxos abaixo.

```bash
# Confirmar que a API está disponível
curl http://localhost:3035/

# Obter access token; guardar accessToken retornado para as rotas administrativas
curl -X POST http://localhost:3035/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"email":"admin@example.com","password":"CardapioDemo2026!"}'

# Consultar cardápio público paginado
curl 'http://localhost:3035/products?name=suco&available=true&page=1&limit=10'

# Identificar mesa pelo QR
curl http://localhost:3035/tables/resolve/mesa-demo-token-2026

# Entrar na sessão; guardar sessionId e participantToken retornados
curl -X POST http://localhost:3035/table-order-sessions \
  -H 'Content-Type: application/json' \
  -d '{"tableToken":"mesa-demo-token-2026","name":"João"}'

# Acompanhar o pedido demonstrativo por token, sem login
curl http://localhost:3035/orders/80000000-0000-4000-8000-000000000001/tracking \
  -H 'X-Order-Tracking-Token: pedido-demo-token-2026'
```

Para enviar uma cesta criada na sessão: `POST /table-order-sessions/{sessionId}/items` com o header de participante e `{productId,quantity}`, seguido de `POST /table-order-sessions/{sessionId}/orders` com o mesmo header. Para aprovar o pedido: `PATCH /orders/{orderId}/status` com Bearer de WAITER e `{ "status": "SENT_TO_KITCHEN" }`. Refresh e logout usam o cookie HttpOnly `refresh_token`; clientes HTTP devem manter um cookie jar entre chamadas.

## 8. Critérios de equivalência para outra stack

1. Reproduzir schema, relações, unicidade, snapshots financeiros e histórico de migrations; dinheiro persistido em centavos.
2. Expor os mesmos caminhos, métodos, formatos de entrada/saída, códigos de erro e visibilidade por perfil. Gerar OpenAPI a partir da implementação e comparar com `/docs-json`.
3. Aplicar a matriz de estados de pedido e a distinção entre pedido avulso, cesta de sessão, pedido individual e conta da visita.
4. Preservar tokens opacos com hash SHA-256 no banco, JWT curto, refresh rotativo em cookie HttpOnly, checagem de Origin e CORS por allowlist.
5. Garantir atomicidade em envio de cesta, ações em lote e fechamento; serializar operações da mesma mesa/conta e detectar revisão de sessão desatualizada.
6. Reproduzir filtros públicos/administrativos, paginação, regra de pedidos visíveis na conta, total por pessoa e métricas com fuso `America/Sao_Paulo`.
7. Validar por testes unitários e de integração para cada regra, contrato HTTP, fluxo de autenticação, permissões e concorrência descritos neste documento. Manter exemplos executáveis para os fluxos de login, cardápio, pedido, mesa e fechamento de conta.

Funcionalidades descritas em documentos de planejamento mas **ausentes da implementação**: frontend, imagem de QR Code, fotos e uploads, modificadores, traduções, tags dietéticas, pagamentos, WebSocket, notificações, cache Redis, recuperação de senha e relatório de vendas. Não são requisitos para uma réplica fiel desta API.
