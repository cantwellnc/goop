# phi-journey

An example microservice that handles PHI. It polls a FHIR R4 server and tracks
each patient's appointment journey, including results and follow-ups.

It is a teaching example. It is **not** production ready or HIPAA compliant.

## Run it

Needs Docker and Go 1.25+.

```sh
cp .env.example .env    # then fill in both values
docker compose up -d --build
go run ./cmd/seed       # synthetic data; retry until HAPI has started (about a minute)

set -a; . ./.env; set +a
curl -s -H "Authorization: Bearer $API_TOKEN" http://localhost:8081/journeys

go run ./cmd/seed -advance    # move journeys forward, then query again
docker compose logs journeyd  # transitions and audit records
docker compose down
```

## API

| Route | Auth | Returns |
| --- | --- | --- |
| `GET /journeys?stage=<stage>` | bearer | All journeys, optionally filtered |
| `GET /journeys/{id}` | bearer | One journey; the ID is the originating `Appointment` ID |
| `GET /healthz` | none | 503 until a poll succeeds, or when polls have gone stale |

## Journey model

A journey starts at one `Appointment`. Orders (`ServiceRequest`) raised in its
`Encounter` belong to it, as do appointments booked `basedOn` those orders, and
the orders raised in those visits.

| Stage | Meaning |
| --- | --- |
| `requested` | Appointment proposed, pending or waitlisted |
| `scheduled` | Booked |
| `checked_in` | Patient has arrived |
| `in_progress` | Encounter under way |
| `follow_up_needed` | An order still needs booking, or needs review |
| `awaiting_results` | A lab or imaging order has no final `DiagnosticReport` |
| `follow_up_scheduled` | Follow-up work is booked |
| `completed` | Nothing outstanding |
| `cancelled`, `no_show` | The originating appointment was lost |

Stages are derived from the current FHIR data on every poll, so they can move
backwards, for example when a follow-up is cancelled. `actions` lists everything
outstanding, not only what determined the stage.

Order type comes from the SNOMED CT code in `ServiceRequest.category`: `108252007`
lab, `363679005` imaging, `387713003` procedure, `11429006` consultation.

## How PHI is handled

| Practice | Where |
| --- | --- |
| Never fetch `Patient`; ask for and decode only the elements needed | `internal/fhir` |
| Hold references in a type that redacts itself when printed, logged or encoded | `internal/phi` |
| Use keyed pseudonyms in logs and audit records | `internal/phi` |
| Keep URLs and response bodies out of errors | `internal/fhir/client.go` |
| Refuse plain HTTP, redirects and cross-origin page links | `internal/fhir/client.go` |
| Require auth; audit each read first and withhold data if auditing fails | `internal/api` |
| Never link records across patients | `internal/journey` |
| Keep the previous state rather than use a partial poll | `cmd/journeyd` |

The API response is the one place patient references leave the service
(`Reveal` in `internal/api`).

## Before using anything like this for real

- Replace the single static token with OAuth2 (SMART Backend Services for FHIR)
  and per-user authorization, so audit records name a real actor.
- Terminate TLS in front of the API, and require TLS to the FHIR server.
- Ship audit records to tamper-evident storage with a retention policy.
- Manage `PSEUDONYM_KEY` and tokens in a secrets manager.
- Persist journey history, encrypted at rest. It is held in memory and lost on
  restart.
- Replace the full resync on every poll with `_lastUpdated` queries or FHIR
  Subscriptions, handling deletions.
- Cover the organizational side: risk assessment, BAAs, access reviews and
  incident response.

## Test

```sh
go test -race ./...
```
