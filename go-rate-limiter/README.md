# Go Rate Limiter (Redis) — Challenge

Implementação de **rate limiter** em Go com:
- Limitação por **IP** e/ou por **Token** (`API_KEY: <TOKEN>`)
- **Token sobrepõe IP** quando presente
- **Bloqueio** por um tempo configurável quando excede o limite
- Persistência e consulta **100% via Redis**
- `docker-compose` para subir Redis + app
- Lógica do limiter separada do middleware
- **Strategy** (interface) para trocar Redis por outro storage

## Como rodar (local)

1) Suba um Redis (ou use o docker-compose):
```bash
docker compose up -d redis
```

2) Crie `.env` na raiz (você pode copiar do exemplo):
```bash
cp .env.example .env
```

3) Rode a aplicação:
```bash
go mod tidy
go run ./cmd/server
```

Server: http://localhost:8080

Endpoints:
- `GET /` retorna JSON
- `GET /healthz` retorna `ok`

## Como rodar via Docker Compose (Redis + App)

```bash
cp .env.example .env
docker compose up --build
```

## Configuração

A aplicação lê variáveis de ambiente e também um `.env` na raiz.

### Chaves principais

- `RL_ENABLE_IP` (default: `true`)
- `RL_ENABLE_TOKEN` (default: `true`)
- `RL_IP_LIMIT_RPS` (default: `5`)
- `RL_IP_BLOCK_FOR` (default: `5m`) — formato Go duration: `30s`, `5m`, `1h`
- `RL_TOKEN_DEFAULT_LIMIT_RPS` (default: `10`)
- `RL_TOKEN_DEFAULT_BLOCK_FOR` (default: `5m`)
- `RL_TOKEN_RULES` (opcional) — formato: `token:limitRPS:blockSeconds` separado por vírgula  
  Ex: `abc123:10:300,def456:100:60`

Redis:
- `REDIS_ADDR` (default: `localhost:6379`)
- `REDIS_PASSWORD`
- `REDIS_DB`

### Regras (como funciona)

1. Se `RL_ENABLE_TOKEN=true` e o header `API_KEY` estiver presente:
   - usa o limite do token (em `RL_TOKEN_RULES`) se existir
   - senão usa o limite default do token (`RL_TOKEN_DEFAULT_*`)
   - **e ignora o limite por IP**
2. Caso não exista token (ou token limiting desligado) e `RL_ENABLE_IP=true`:
   - aplica limite por IP
3. Ao exceder o limite dentro de 1 segundo:
   - responde `HTTP 429`
   - body: `you have reached the maximum number of requests or actions allowed within a certain time frame`
   - cria uma chave de bloqueio no Redis com TTL = `BlockFor`
   - durante o bloqueio, todas as requisições daquele IP/token recebem 429

### Algoritmo

- **Fixed window de 1 segundo**: contador por `epochSecond`:
  - `rl:count:<ip|token>:<id>:<unixSecond>`
- O contador expira rápido (2s) só para limpeza.
- Bloqueio:
  - `rl:block:<ip|token>:<id>` com TTL = `BlockFor`

## Testes

Os testes usam `miniredis` (Redis em memória) para validar a lógica.

```bash
go test ./...
```

## Estrutura do projeto

- `cmd/server` — entrypoint (porta 8080)
- `internal/limiter` — lógica do rate limiter (separada do HTTP)
- `internal/httpserver` — middleware + rotas
- `internal/storage/redisstore` — implementação Redis da interface de storage
- `internal/config` — leitura/parsing de env/.env

## Exemplo rápido (curl)

### Sem token (limitação por IP)

```bash
for i in $(seq 1 10); do curl -s -o /dev/null -w "%{http_code}\n" http://localhost:8080/; done
```

### Com token (limitação por token)

```bash
for i in $(seq 1 20); do curl -s -o /dev/null -w "%{http_code}\n" -H "API_KEY: abc123" http://localhost:8080/; done
```


> Nota: para manter o projeto 100% executável sem baixar dependências externas (ambiente offline), o cliente Redis foi implementado via protocolo RESP (mínimo necessário). Por simplicidade, `REDIS_PASSWORD` deve ficar vazio e `REDIS_DB=0`.
