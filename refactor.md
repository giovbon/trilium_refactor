# Refactor do backend Trilium em Go

./run.sh           # sobe tudo
./run.sh --build   # força rebuild do frontend antes de subir

## Visão geral da arquitetura atual

A aplicação agora funciona em modo híbrido durante a migração:

```text
.
├── backend/            # Backend principal em Go (API, auth, WebSocket, arquivos, proxy)
├── frontend/           # Frontend original do Trilium (Vite)
├── legacy-backend/     # Backend Node/TS original isolado para recursos ainda não portados
├── patches/            # Patches do workspace pnpm
├── package.json        # Scripts do workspace (build do frontend etc.)
├── pnpm-workspace.yaml
└── pnpm-lock.yaml
```

O **backend em Go é o ponto de entrada da aplicação**. Ele:

- serve o build do frontend em `frontend/dist`;
- autentica o usuário, gerencia sessão, cookies e CSRF;
- atende as rotas já reescritas em Go (notas, árvore, branches, atributos, anexos, revisões, opções, arquivos, estatísticas, etc.);
- expõe o WebSocket `/ws`;
- encaminha rotas ainda não portadas para o backend Node legado isolado;
- encaminha eventos em tempo real do backend legado para o WebSocket do Go.

O **backend Node legado** (`legacy-backend/`) é iniciado automaticamente em uma porta interna loopback (`127.0.0.1:18089`) quando o Go inicia. Ele:

- abre o mesmo banco SQLite do Go;
- roda o core original do Trilium com os recursos avançados ainda não reescritos;
- aceita apenas requisições internas identificadas por um token compartilhado;
- não expõe WebSocket próprio: mensagens `frontend-update` são enviadas ao Go e retransmitidas aos clientes conectados;
- recarrega o cache interno (`becca`) quando o Go faz alterações no banco.

Assim, a aplicação completa continua funcionando com o frontend original, enquanto novas rotas podem ser passadas para Go aos poucos.

## Estrutura criada

### `frontend/`
Cópia do app client original do Trilium (`Trilium/apps/client`), com ajustes de caminhos para viver na raiz do workspace:

- `vite.config.mts`
- `vite-plugins.mts`
- `tsconfig*.json`
- imports relativos para `node_modules` e para `legacy-backend/packages`;
- `frontend/public/favicon.ico`;
- build gerado em `frontend/dist`.

O build do frontend continua sendo feito pelo Vite:

```bash
pnpm run frontend:build
```

### `legacy-backend/`
Parte do backend original ainda não migrada, isolada da aplicação Go:

- `legacy-backend/apps/server/`: servidor Express/TS original;
- `legacy-backend/packages/`: pacotes de workspace necessários (`trilium-core`, `commons`, `codemirror`, `ckeditor5`, `highlightjs`, `share-theme`, etc.);
- `legacy-backend/apps/server/src/bridge_main.ts`: entrada especial do modo híbrido;
- `legacy-backend/tsconfig.base.json`.

O bridge (`bridge_main.ts`) faz:

1. inicializa o core original usando o mesmo `TRILIUM_DATA_DIR` / `TRILIUM_DOCUMENT_PATH` do Go;
2. registra um `MessagingProvider` que encaminha mensagens WebSocket para o Go;
3. constrói o app Express original;
4. escuta somente em loopback na porta configurada por `TRILIUM_LEGACY_PORT` (padrão `18089`).

Foram feitos ajustes pontuais no código copiado do servidor legado:

- bypass de autenticação/CSRF quando a requisição vem do Go com `x-trilium-go-internal` válido;
- suporte ao header `x-trilium-go-authenticated` no `/bootstrap` para refletir a sessão autenticada pelo Go;
- endpoint interno `POST /internal/reload-becca` para o Go avisar que o cache em memória do Node precisa ser recarregado;
- recarregamento do cache `becca` após alterações feitas pelo Go.

### `backend/`
O backend Go foi ampliado com:

- `cmd/trilium/main.go`
  - inicializa o banco;
  - inicia o backend Node legado automaticamente (se disponível);
  - inicia o servidor HTTP;
  - encerra o processo legado junto com o Go;
- `internal/config/config.go`
  - `FrontendDir` (`TRILIUM_GO_FRONTEND_DIR`);
  - `LegacyBackendURL` (`TRILIUM_GO_LEGACY_URL`, padrão `http://127.0.0.1:18089`);
  - `LegacyBackendToken` (`TRILIUM_GO_LEGACY_TOKEN`, padrão `trilium-go-local-bridge`);
  - `LegacyAutostart` (`TRILIUM_GO_LEGACY_AUTOSTART`, padrão `true`);
  - `LegacyEntrypoint` (`TRILIUM_GO_LEGACY_ENTRYPOINT`);
  - detecção automática de `frontend/dist` e do entrypoint do legado;
- `internal/api/legacy.go`
  - proxy HTTP do Go para o backend Node legado;
  - fallback automático para rotas `/api/...`, `/etapi/...`, `/share/...` e `/mcp` não registradas no Go;
  - endpoint interno `POST /internal/legacy/broadcast` para receber mensagens do Node e retransmitir via WebSocket do Go;
  - `notifyLegacyReload()` para atualizar o cache `becca` do Node após escritas feitas pelo Go;
- `internal/api/auth.go`
  - `/bootstrap` agora combina dados do Go com dados do legado quando disponível, incluindo:
    - icon packs e CSS dos ícones (Boxicons etc.);
    - tema e URLs de CSS;
    - opções completas do cliente;
    - fontes de preload;
    - mantendo sessão, CSRF e flags de autenticação sob controle do Go;
- `internal/api/router.go`
  - suporte a fallback delegado ao proxy legado;
- `internal/api/static.go`
  - serve `frontend/dist`;
  - suporta caminhos versionados `assets/vX/...` independentemente da versão informada pelo bootstrap;
  - serve `manifest.webmanifest`, `robots.txt`, ícones etc.;
  - evita devolver `index.html` para assets inexistentes;
- `internal/api/ws.go`
  - além das mensagens geradas pelo Go, transmite mensagens brutas recebidas do backend legado;
- `internal/store/schema.sql`
  - substituído pelo schema completo do Trilium original (todas as tabelas: notificações, ETAPI tokens, sessões, keyring, user_data, etc.);
  - mantida a tabela adicional `go_sessions` usada pelo Go;
- `internal/store/entity_changes.go` / `store.go`
  - `entity_changes` usa `INSERT OR REPLACE`, compatível com o índice único original `(entityName, entityId)`;
  - deduplicação de dados antigos antes de aplicar o schema atualizado.

## Rotas: o que já é Go e o que ainda vai para o legado

### Em Go
- autenticação/sessão/CSRF:
  - `/bootstrap`, `/login`, `/logout`, `/set-password`;
  - `/api/health-check`, `/api/password/change`;
- árvore e opções;
- notas, branches, atributos, anexos, revisões;
- arquivos/imagens principais;
- recent notes/changes, deleted notes, stats, app-info;
- WebSocket `/ws`.

### Ainda no legado (via proxy automático do Go)
- busca avançada;
- notas especiais/calendário/diário;
- notificações, lembretes e canais;
- scripts/plugins/backend scripting;
- sincronização, importação/exportação;
- LLM chat, OCR;
- board, mapas relacionais/note map;
- sessão protegida/criptografia;
- ETAPI/share;
- demais endpoints ainda não registrados em `backend/internal/api/`.

As rotas em `misc.go` e `special.go` já usam `apiRouteLegacy(...)` para alternar automaticamente entre implementação Go (quando o legado não está ativo) e proxy para o Node (quando está ativo).

## Como instalar e rodar

### 1. Instalar dependências do workspace Node

Na raiz do repositório:

```bash
pnpm install
```

### 2. Gerar o build do frontend

```bash
pnpm run frontend:build
```

O build fica em `frontend/dist`.

### 3. Iniciar a aplicação completa

```bash
cd backend
go run ./cmd/trilium
```

ou, na raiz:

```bash
pnpm run backend:run
```

Por padrão:

- Go escuta em `:8080`;
- o frontend é servido em `http://localhost:8080/`;
- o legado Node é iniciado automaticamente em `127.0.0.1:18089`;
- o banco fica em `backend/data/trilium.db` quando executado de dentro de `backend/`.

### Variáveis de ambiente relevantes

Go:
- `TRILIUM_GO_ADDR` — endereço HTTP do Go (padrão `:8080`);
- `TRILIUM_GO_DATA_DIR` — diretório de dados;
- `TRILIUM_GO_DB_PATH` — caminho do SQLite;
- `TRILIUM_GO_FRONTEND_DIR` — caminho do build do frontend;
- `TRILIUM_GO_CORS_ORIGINS` — origens CORS permitidas;
- `TRILIUM_GO_DISABLE_CSRF`;
- `TRILIUM_GO_LEGACY_URL` — URL interna do legado (padrão `http://127.0.0.1:18089`);
- `TRILIUM_GO_LEGACY_AUTOSTART` — `true`/`false`;
- `TRILIUM_GO_LEGACY_ENTRYPOINT` — caminho do `bridge_main.ts`;
- `TRILIUM_GO_LEGACY_TOKEN` — token interno compartilhado.

Legado Node (normalmente injetadas automaticamente pelo Go):
- `TRILIUM_DATA_DIR`;
- `TRILIUM_DOCUMENT_PATH`;
- `TRILIUM_RESOURCE_DIR`;
- `TRILIUM_LEGACY_HOST`;
- `TRILIUM_LEGACY_PORT`;
- `TRILIUM_LEGACY_INTERNAL_TOKEN`;
- `TRILIUM_GO_INTERNAL_URL`.

## Fluxo de migração incremental

Para portar uma nova rota para Go:

1. implementar o handler no pacote `backend/internal/api`;
2. registrar a rota com `s.apiRoute(...)` em vez de `s.apiRouteLegacy(...)`;
3. se a rota deixa de existir no legado, nada mais é necessário: o fallback é automático para o que não estiver registrado no Go;
4. conforme o legado for esvaziado, remover `bridge_main.ts` e, por fim, a pasta `legacy-backend/` e as dependências Node.

Importante: qualquer nova rota Go que altere o banco deve passar pelo mecanismo de reload do `becca` do legado. Hoje isso acontece automaticamente para requisições não-GET bem-sucedidas em rotas Go (`notifyLegacyReload()`).

## Testes e validação executados

Backend Go:

```bash
cd backend
go build ./...
go test ./...
go vet ./...
```

Frontend:

```bash
pnpm run frontend:build
```

Teste manual do fluxo completo:
- build do frontend servido pelo Go na raiz `/`;
- `favicon.ico`, manifest, assets `src/*.js`, CSS e fontes;
- `/bootstrap` com icon packs e tema do legado;
- login/CSRF;
- criação de nota no Go;
- busca na rota legada enxergando a nota criada no Go (validação do reload do `becca`);
- criação de nota via rota legada e recebimento de `frontend-update` no WebSocket do Go;
- encerramento conjunto dos processos Go e Node.

## Limitações/observações atuais

- Durante a transição, Go e Node compartilham o mesmo SQLite; os dois usam WAL e conexões separadas. O uso é adequado para desenvolvimento/local e migração incremental, mas o ideal é concluir o port e manter apenas um processo escrevendo no banco.
- O processo Node legado depende de `node_modules` instalado na raiz (`pnpm install`). Sem isso, o Go inicia em modo Go-only e as rotas avançadas não ficam disponíveis.
- O visualizador de PDF (`pdfjs-viewer`) ainda não foi copiado/gerado junto do frontend; recursos que dependem de `/pdfjs/` precisam desse passo adicional quando forem usados.
- Alguns endpoints Go já implementados são mais simples que o original; para recursos ainda em evolução, prefira manter a rota marcada como `apiRouteLegacy` até o port completo.
- O fallback de rotas não registradas cobre `/api/*` (com auth/CSRF do Go), além de `/etapi/*`, `/share/*` e `/mcp` (com autenticação própria do legado).

## Script `run.sh`

Na raiz do projeto há um script que sobe a aplicação completa e gerencia as portas:

```bash
./run.sh
./run.sh --build   # força rebuild do frontend antes de subir
```

O script:

- encerra processos antigos registrados em `.run/trilium.pid`;
- fecha qualquer processo que esteja escutando na porta pública do Go (padrão `8080`);
- fecha qualquer processo que esteja escutando na porta interna do legado (padrão `18089`), inclusive processos órfãos de execuções anteriores;
- gera o build do frontend se `frontend/dist` ainda não existir;
- compila e inicia o binário Go;
- ao receber `SIGINT`/`SIGTERM` (ou ao sair), encerra o Go, o legado e garante que as duas portas fiquem livres.

Variáveis aceitas: `TRILIUM_GO_ADDR`, `TRILIUM_GO_LEGACY_URL`, `TRILIUM_GO_DATA_DIR`, `TRILIUM_GO_DB_PATH`, `TRILIUM_GO_FRONTEND_DIR`, `TRILIUM_GO_LEGACY_AUTOSTART`.

## Docker

Arquivos adicionados na raiz:

- `Dockerfile` multi-stage:
  1. `node:22-bookworm-slim` instala dependências com pnpm, executa `pnpm run frontend:build` e mantém o `legacy-backend`;
  2. `golang:1.26-bookworm` compila o backend Go estaticamente;
  3. runtime `node:22-bookworm-slim` contém o binário Go, `frontend`, `legacy-backend` e `node_modules`; expõe a porta `8080` e persiste dados em `/app/data`.
- `docker-compose.yml` com volume `trilium-data:/app/data`, healthcheck e porta configurável por `TRILIUM_PORT`.
- `.dockerignore` excluindo `Trilium/`, `node_modules`, `frontend/dist`, dados locais, logs e artefatos.

Build e execução com Docker:

```bash
docker compose build
docker compose up
```

Ou manualmente:

```bash
docker build -t trilium-go-refactor .
docker run --rm -p 8080:8080 -v trilium-data:/app/data trilium-go-refactor
```

## SQLite no modo híbrido

Durante a transição, o SQLite é compartilhado pelos dois processos:

- o Go abre/cria/inicializa o arquivo (`modernc.org/sqlite`);
- o backend legado abre o mesmo arquivo (`better-sqlite3`).

Portanto, **o SQLite não é gerenciado exclusivamente pelo legado**: os dois processos leem e escrevem no mesmo banco. Para reduzir riscos:

- o Go executa o schema completo compatível com o Trilium original;
- ambos usam WAL;
- alterações feitas pelo Go disparam `POST /internal/reload-becca` no legado, mantendo o cache em memória do Node sincronizado;
- alterações feitas pelo legado são propagadas para o WebSocket do Go.

Quando toda a migração terminar e o `legacy-backend/` for removido, o SQLite passará a ser gerenciado apenas pelo Go.
