# Regras de implementação, segurança e compatibilidade

## Contrato público

A [especificação de referência, § 6](../CARDAPIO_API_PROJECT.md) define método, caminho, acesso, campos, filtros e efeitos de cada rota. Preservar também cookies, headers, nomes em camelCase, valores dos enums e distinção entre campo omitido e `null`. Manter os caminhos sem prefixo, `GET /` respondendo `200` com JSON `{"message":"Enjoy the silence...","version":"0.1.0"}`, Swagger em `/docs` e OpenAPI em `/docs-json`.

Preservar o envelope de erro com `statusCode`, `message` e `error`, incluindo `code` ou `unavailableProductIds` quando aplicável. Validar entradas com 400, reproduzir 401/404 de credencial conforme a rota, 403 de perfil, 409 de conflito e 422 de total fora da faixa. Email duplicado retorna 409 com `EMAIL_ALREADY_IN_USE`. Para sessões de mesa, a leitura retorna `ETag: "{revision}"` e as mutações enviam o valor esperado em `If-Match`; divergências com a referência serão resolvidas na verificação de paridade antes de alterar esse contrato.

## Ambiente e credenciais

| Configuração | Regra |
| --- | --- |
| `DATABASE_URL`, `JWT_SECRET` | Exigir conexão configurada e segredo HS256 com pelo menos 32 bytes. Falhar na inicialização em caso de configuração inválida. |
| `PORT`, `NODE_ENV` | Porta inteira 1–65535, padrão 3035. Preservar a variável de ambiente da referência para selecionar desenvolvimento ou produção. |
| `CORS_ORIGINS` | Origens HTTP(S) exatas separadas por vírgulas, sem caminho ou barra final. Padrão local `http://localhost:5173`. Lista explícita obrigatória em produção. |
| `AUTH_COOKIE_SAME_SITE` | Padrão `strict`. Permitir `none` somente em produção com HTTPS. |

- Habilitar CORS com credenciais e os headers `Authorization`, `X-Order-Tracking-Token`, `X-Table-Participant-Token` e `If-Match`. Exigir e verificar `Origin` no refresh e logout, inclusive quando a chamada vier de fora de um navegador.
- Aplicar o limite global de 100 requisições por 60 segundos. Conferir comportamento de excesso e identificação do cliente nos testes de paridade.
- Assinar e validar JWT exclusivamente com HS256. Access token dura 15 minutos. Rotacionar refresh com janela de 7 dias e teto absoluto de 30 dias por família. Consumir o refresh e emitir seu sucessor atomicamente. O cookie `refresh_token` é HttpOnly, com caminho `/auth` e Secure em produção. Logout revoga o refresh presente, limpa o cookie e retorna 204.
- Validar senhas de 12 a 128 caracteres no login e cadastro. Usar PBKDF2-HMAC-SHA256 com sal aleatório e 600.000 iterações para hashes de senha. Restringir cadastro/listagem de equipe a OWNER e MANAGER e os perfis gerenciados a MANAGER, WAITER e KITCHEN. Provisionar OWNER externamente ou via comando local, recusado em produção.
- Gerar tokens opacos de QR, participante e acompanhamento com `crypto/rand`. Persistir apenas SHA-256 e entregar o original na emissão. Verificar escopo da credencial em cada acesso. O ID do recurso sozinho não autoriza leitura pública de pedido ou conta.
- Omitir senhas, hashes e tokens de respostas de consulta e logs, inclusive tokens QR em URLs. Manter arquivos `.env` fora do controle de versão. Restringir seed repetível e credenciais demonstrativas ao desenvolvimento.

## Dados e implementação Go

- Validar UUIDs, limites e tipos na fronteira HTTP. Interpretar o preço em reais com precisão decimal de até duas casas, maior que zero. Evitar ponto flutuante binário para calcular centavos.
- Limitar produto e pedido a 2.147.483.647 centavos. Fazer multiplicação e soma verificadas antes da persistência. Acumular contas em inteiro largo e validar o limite de inteiro seguro de JSON antes de responder.
- Usar SQL parametrizado e propagar `context.Context` nas consultas. Preservar unicidade e integridade com constraints, inclusive sob concorrência. Proteger escrita, mudança de estado e efeitos relacionados na mesma transação.
- Manter snapshots e dados históricos após mudanças de catálogo e encerramento de visita. Guardar o perfil de quem aprovou no momento da aprovação para a consulta posterior da conta.
- Usar `gofmt`, `go vet ./...` e `go test ./...` como verificações do módulo. Cobrir os limites, os dois lados de cada permissão e os conflitos com PostgreSQL. Comparar o OpenAPI gerado e os fluxos HTTP executáveis com a referência antes de declarar paridade.
