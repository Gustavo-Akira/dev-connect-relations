# Dev-connect-relations

Go project to manage relationships, stacks, and recommendations using Neo4j as a graph database.

It integrates with other DevConnect projects:

- [DevConnect (profile ,auth and projects)](https://github.com/Gustavo-Akira/devconnect)
- [DevConnect frontend(React frontend)](https://github.com/Gustavo-Akira/devconnect-frontend)

**Overview**

HTTP REST service written in Go using gin.

Graph database: Neo4j (driver neo4j-go-driver/v5).

Messaging: Kafka (consumer for profile creation events).

Architecture: inbound/outbound adapters, domain, application (use cases) — clear separation of responsibilities.

**Main Components**

- cmd/api/main.go: application entry point, initializes infrastructure, routes, and Kafka consumers.

- internal/adapters/inbound/rest: HTTP controllers by resource (profile, relation, stack, city, recommendation).

- internal/adapters/outbound/repository: Neo4j implementations of domain repositories.

- internal/domain: domain entities and services (profile, city, stack, relation, recommendation).

- internal/application: composed use cases (e.g., relation pagination).

**Reject an incoming friendship request**

`PATCH /relation/reject/:fromId/:toId`, where `fromId` is the sender and
`toId` is the authenticated recipient. Changes only a directed, pending
`FRIEND` relationship to `REJECTED` (HTTP 204). A missing or ineligible
request, including a repeated rejection, returns 409 without changing its
state. Requests from other authenticated users return 403; requests
without a JWT cookie return 401. Accepted friendships and blocks are not removed by rejection.

**Cancel an outgoing friendship request**

`PATCH /relation/cancel/:fromId/:toId`, where `fromId` is the authenticated
sender. Removes only a directed `FRIEND/PENDING` edge (HTTP 204), so neither
profile has a pending request. There is no separate cancellation history.
Missing, reversed, already decided or non-friend requests return 409 without
changing the relationship; other authenticated users receive 403 and a missing
JWT cookie returns 401. A competing accept and cancel cannot both succeed.

**End an accepted friendship**

`PATCH /relation/unfriend/:fromId/:toId`. Either authenticated participant
can remove an existing `FRIEND/ACCEPTED` edge, regardless of its stored
direction (HTTP 204). Missing or ineligible friendships, including a repeated
removal, return 409. Pending invitations, blocks and other relationships are
preserved; non-participants receive 403 and requests without JWT receive 401.
Concurrent removals of the same friendship result in one successful removal.

**Unblock a user**

`PATCH /relation/unblock/:fromId/:toId` removes only the authenticated sender's
directed `BLOCK` (204); absent or reverse blocks return 409, other actors
403, no JWT 401, invalid or equal IDs 400. No previous friendship is restored.
While blocked, `POST /relation` rejects incompatible changes with 409 in either
direction (including reverse blocks in the single-edge model). A retry of the
owner's block is allowed. Legacy acceptance rejects incompatible requests with
its existing error status. Pair writes acquire locks in canonical ID order.

**List connections by category**

`GET /relation/categories/:fromId/:category?page=0` is private to the
authenticated profile identified by `fromId`. Categories are:

- `incoming`: received FRIEND/PENDING requests.
- `outgoing`: sent FRIEND/PENDING requests.
- `friends`: FRIEND/ACCEPTED in either direction.
- `blocks`: only blocks created by the authenticated profile.

Returns `Category`, `Data`, `Page`, `TotalItems`, `TotalPages`, `HasNext` and
`HasPrevious`. Each item preserves the stored FromID/ToID direction (for
mutations) and includes CounterpartID/CounterpartName (for profile navigation).
Pages contain up to 20 items, ordered by counterpart ID with edge ID as a
tie-breaker; the category filter applies before the page and count. Empty
pages return an empty array. Pagination is stable for an unchanged graph,
not a snapshot across concurrent mutations. Invalid category/page returns
400; another authenticated profile receives 403, no JWT cookie 401.
Legacy list endpoints and shared authentication middleware are unchanged.
An invalid cookie is rejected before the handler, with the middleware's
existing error response (currently HTTP 200 with an error object, not a page).

**Technical Decisions**

- Go + Gin: performance, simplicity, and static typing.

- Neo4j: natural model for relationships between profiles, cities, and stacks; graph-based recommendation queries.

- Kafka: event-driven decoupling (e.g., profile.created) to asynchronously react to profile creation.

- Hexagonal architecture (ports/adapters): improves testability and infrastructure replaceability.

- Neo4j reconnection logic: retry strategy during startup to support Docker Compose orchestration (prevents failures when Neo4j is still starting).

**How to Run (Local / Docker)**

To run the API on the host, start the shared Kafka infrastructure (only if it
isn't already running from another DevConnect repository) and the Relations
Neo4j container:

```bash
docker compose -f docker-compose-infra.yml up -d
docker compose up -d neo4j
go run ./cmd/api
```

The host API defaults to `localhost:29092`: Kafka advertises this address to
host clients. When the API runs in Docker Compose, it uses `kafka:9092` on
the shared `dev-connect` network instead. Set `KAFKA_SERVER` to override
the default for a different broker.

- The application waits for Neo4j for N attempts before failing. This can be controlled via environment variables (optional):

    - NEO4J_RETRY_COUNT (default: 10)

    - NEO4J_RETRY_INTERVAL_SECONDS (default: 5)

**Relevant Environment Variables**

- NEO4J_URI (e.g., neo4j://neo4j:7687)

- NEO4J_USER (e.g., neo4j)

- NEO4J_PASSWORD

- `KAFKA_SERVER` (e.g., `localhost:29092` on the host or `kafka:9092` in Compose)

- KAFKA_PROFILE_CREATED_TOPIC (e.g., dev-profile.created.v1)

- KAFKA_GROUP_ID (consumer group)

- AUTH_URL (authentication service endpoint used by the middleware)

- NEO4J_RETRY_COUNT

- NEO4J_RETRY_INTERVAL_SECONDS

**Health / Robustness**

- Startup reconnection: the application repeatedly attempts to create the Neo4j driver and verify connectivity before starting, reducing errors in Docker-based environments where Neo4j may take time to become available.

- It is recommended to add healthcheck endpoints (liveness/readiness) when orchestrating with Kubernetes.

**Profile ID uniqueness**

Startup creates a uniqueness constraint on `Profile.id` before accepting requests
or consuming events. Repeated creates return the stored profile without replacing
its name. This does not change how Kafka offsets are committed.

If an existing database may contain duplicates, check it before upgrading:

```cypher
MATCH (p:Profile)
WHERE p.id IS NOT NULL
WITH p.id AS id, count(*) AS occurrences
WHERE occurrences > 1
RETURN id, occurrences;
```

If duplicates exist, startup fails rather than discarding profiles or relationships.
Reconcile the duplicate nodes and their relationships before restarting. The
configured Neo4j user must be authorized to create the constraint.

**Tests**

- Unit tests are organized by package (domain, adapters, application).

- For Neo4j integration tests, there is support for running a Neo4j container during tests (see internal/tests/neo4j_container.go).

Contributions and issues are welcome.