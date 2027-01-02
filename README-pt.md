# Dev-connect-relations

Projeto Go para gerenciar relações, stacks e recomendações usando Neo4j como banco de grafos.

Faz conexão com outros projetos do dev-connect como:
- [DevConnect (perfis,auth e projetos)](https://github.com/Gustavo-Akira/devconnect)
- [DevConnect frontend(frontend React)](https://github.com/Gustavo-Akira/devconnect-frontend)

**Visão Geral**
- Serviço HTTP REST escrito em Go usando `gin`.
- Banco de grafos: Neo4j (driver `neo4j-go-driver/v5`).
- Mensageria: Kafka (consumidor para eventos de perfil criado).
- Arquitetura: adaptadores inbound/outbound, domínio, aplicação (use-cases) — separação clara de responsabilidades.

**Principais Componentes**
- `cmd/api/main.go`: entrada da aplicação, inicializa infra, rotas e consumidores Kafka.
- `internal/adapters/inbound/rest`: controladores HTTP por recurso (profile, relation, stack, city, recommendation).
- `internal/adapters/outbound/repository`: implementações Neo4j para repositórios de domínio.
- `internal/domain`: entidades e serviços do domínio (profile, city, stack, relation, recommendation).
- `internal/application`: casos de uso compostos (ex.: paginação de relações).

**Recusar uma solicitação de amizade recebida**

`PATCH /relation/reject/:fromId/:toId`, em que `fromId` é o remetente e
`toId` é o destinatário autenticado. Altera apenas uma relação `FRIEND`
pendente na direção informada para `REJECTED` (HTTP 204). Uma solicitação
inexistente ou inelegível, inclusive uma recusa repetida, retorna 409 sem
alterar o estado. Outro usuário autenticado recebe 403; a ausência do cookie
JWT retorna 401. Amizades aceitas e bloqueios não são removidos pela recusa.

**Cancelar uma solicitação de amizade enviada**

`PATCH /relation/cancel/:fromId/:toId`, em que `fromId` é o remetente
autenticado. Remove apenas a aresta direcionada `FRIEND/PENDING` (HTTP 204),
sem manter histórico separado de cancelamento. Solicitações inexistentes,
invertidas, já decididas ou de outro tipo retornam 409 sem alterar a relação.
Outro usuário autenticado recebe 403 e a ausência do JWT retorna 401.
Aceite e cancelamento concorrentes não podem ambos ter sucesso.

**Desfazer uma amizade aceita**

`PATCH /relation/unfriend/:fromId/:toId`. Qualquer participante autenticado
pode remover uma relação `FRIEND/ACCEPTED` existente, independentemente da
direção armazenada (HTTP 204). Amizades inexistentes ou inelegíveis,
inclusive uma remoção repetida, retornam 409. Convites pendentes, bloqueios e
outros vínculos são preservados; terceiros recebem 403 e a ausência do JWT
retorna 401. Remoções concorrentes da mesma amizade têm apenas um sucesso.

**Desbloquear usuário**

`PATCH /relation/unblock/:fromId/:toId` remove apenas o `BLOCK` dirigido do
remetente autenticado (204); bloqueios ausentes ou inversos retornam 409,
terceiros 403, sem JWT 401, IDs inválidos ou iguais 400. Não restaura amizades.
Enquanto bloqueado, `POST /relation` recusa alterações incompatíveis com 409
em ambas as direções (inclusive bloqueio inverso no modelo de aresta única).
Uma repetição do bloqueio pelo autor é permitida. O aceite legado mantém
seu código de erro. Escritas do par usam locks em ordem canônica de ID.

**Decisões Técnicas**
- Go + Gin: performance, simplicidade e tipagem estática.
- Neo4j: modelo natural para relações entre perfis, cidades e stacks; consultas de recomendação baseadas em grafos.
- Kafka: desacoplamento via eventos (ex.: profile.created) para ouvvir criação de perfis assíncrona.
- Estrutura hexagonal (ports/adapters) para facilitar testes e troca de infra.
- Reconexão ao Neo4j: adicionada lógica de retry na inicialização para suportar orquestração com Docker Compose (evita falha quando Neo4j ainda está iniciando).

**Como rodar (local / Docker)**
Para rodar a API no host, suba a infraestrutura compartilhada do Kafka
(só se ela ainda não estiver rodando a partir de outro repositório do
DevConnect) e o contêiner Neo4j do Relations:

```bash
docker compose -f docker-compose-infra.yml up -d
docker compose up -d neo4j
go run ./cmd/api
```

No host, a API usa `localhost:29092` por padrão: é o endereço que o Kafka
anuncia aos clientes do host. Quando a API roda no Docker Compose, usa
`kafka:9092` na rede compartilhada `dev-connect`. Para outro broker, ajuste
`KAFKA_SERVER`.

- A aplicação agora espera pelo Neo4j até N tentativas antes de falhar. Controle via variáveis de ambiente (opcional):
  - `NEO4J_RETRY_COUNT` (padrão `10`)
  - `NEO4J_RETRY_INTERVAL_SECONDS` (padrão `5`)

**Variáveis de ambiente relevantes**
- `NEO4J_URI` (ex.: `neo4j://neo4j:7687`)
- `NEO4J_USER` (ex.: `neo4j`)
- `NEO4J_PASSWORD`
- `KAFKA_SERVER` (ex.: `localhost:29092` no host ou `kafka:9092` no Compose)
- `KAFKA_PROFILE_CREATED_TOPIC` (ex.: `dev-profile.created.v1`)
- `KAFKA_GROUP_ID` (ex.: grupo do consumidor)
- `AUTH_URL` (endpoint do serviço de autenticação usado pelo middleware)
- `NEO4J_RETRY_COUNT`
- `NEO4J_RETRY_INTERVAL_SECONDS`

**Health / Robustez**
- Reconexão de startup: a aplicação tenta criar o driver Neo4j e verificar conectividade repetidas vezes antes de iniciar, reduzindo erros em arranjos Docker onde o Neo4j pode demorar para ficar pronto.
- Recomenda-se adicionar endpoints de healthcheck (liveness/readiness) caso for orquestrar em Kubernetes.

**Testes**
- Testes unitários estão organizados por pacote (`domain`, `adapters`, `application`).
- O workflow Tests do GitHub Actions roda em PRs para main e pushes na main, com Go conforme go.mod e Docker para Testcontainers (Neo4j 5.20 com APOC).
- Para executar a mesma suíte localmente, inicie o Docker e rode `go test ./... -count=1 -p=1 -v`. Os testes de integração iniciam seus próprios containers, sem Compose. Os pacotes rodam serialmente para limitar o consumo de recursos; falhas de testes ou containers tornam o check vermelho.


Contribuições e issues são bem-vindas.
