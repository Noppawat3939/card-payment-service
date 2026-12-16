## Credit Card Payment Service

A RESTful API service for processing credit card payments through a Third-Party Payment Gateway, written in Go.

---

#### 1. Overview

The Payment Gateway API enables developers and businesses to securely integrate credit card payment processing into their applications. This service acts as a **Payment Adapter** between the merchant's system and a Third-Party Payment Gateway.

```
Merchant registers and receives API Key
        │
        ▼
Client (Web / Mobile / Backend)
        │
        ▼
Credit Card Payment Service   ◄──── Webhook / Callback
        │
        ▼
Third-Party Payment Gateway
```

**Features**

- Merchant registration and activation, with API key issuance (the key is shown only once and stored hashed)
- Authorize + Capture (2-step) and Direct Charge (1-step) payments
- Void an authorized transaction, and Refund a captured one (asynchronous, completed by webhook)
- Idempotency via the `Idempotency-Key` header (stored in PostgreSQL)
- Distributed lock per transaction (Redis) to prevent concurrent capture / void / refund
- Webhook receiver with HMAC-SHA256 signature verification, and merchant notification with retry
- Gateway interface with a mock implementation and predefined test cards

---

#### 2. Tech Stack

| Area            | Technology                                  |
| --------------- | ------------------------------------------- |
| Language        | Go                                          |
| HTTP framework  | [Gin](https://github.com/gin-gonic/gin)     |
| Database        | PostgreSQL 16 via GORM, SQL migrations      |
| Cache / Lock    | Redis 7                                     |
| Logging         | zerolog (structured, pretty in `develop`)   |
| Local dev       | Docker Compose, [Air](https://github.com/air-verse/air) live reload, [golang-migrate](https://github.com/golang-migrate/migrate) |

---

#### 3. Getting Started

##### 3.1 Environment variables

Create `.env.local` in the project root:

| Variable         | Description                                  |
| ---------------- | -------------------------------------------- |
| `APP_ENV`        | Runtime environment (`develop` enables pretty logs) |
| `APP_PORT`       | HTTP port the server listens on              |
| `DB_HOST` / `DB_PORT` / `DB_USER` / `DB_PASSWORD` / `DB_NAME` | PostgreSQL connection |
| `REDIS_HOST` / `REDIS_PORT` | Redis connection                  |
| `WEBHOOK_SECRET` | Secret used to verify the `X-Signature` HMAC of incoming gateway webhooks |

##### 3.2 Run locally

```bash
make compose-up         # start PostgreSQL and Redis
make migrate-up-one     # apply migrations (run once per migration file, 3 files)
make run                # go run ./cmd/server/main.go
make dev                # or run with live reload (air)
```

Other targets: `make compose-down`, `make compose-logs`, `make db-reset`, `make migrate-down-one`, `make migrate-version`, `make tidy`.

##### 3.3 Test cards (mock gateway)

| Card number        | Result               |
| ------------------ | -------------------- |
| `4242424242424242` | Success              |
| `4000000000000002` | Declined             |
| `4000000000009995` | Insufficient funds   |
| `4000000000000069` | Expired card         |

---

#### 4. Project Structure

```text
card-payment-service/
├── cmd/server/main.go            # Entry point: config, DB, Redis, router, graceful shutdown
├── document/.dbml                # Database design markup
├── internal/
│   ├── config/                   # Environment configuration
│   ├── domain/                   # Entities and domain errors
│   │   ├── api_key.go, error.go, idempotency_key.go
│   │   └── merchant.go, refund.go, transaction.go
│   ├── service/                  # Business logic
│   │   ├── auth_service.go       # API key validation
│   │   ├── merchant_*.go         # Registration, activation, API key generation
│   │   ├── payment_*.go          # Authorize / capture / charge / void / refund,
│   │   │                         #   gateway calls, transactions, idempotency
│   │   └── webhook_service.go    # Refund webhook handling + merchant notification
│   ├── handler/                  # HTTP handlers
│   │   ├── dto/                  # Request / response DTOs
│   │   ├── mapper/               # Request -> service input mappers
│   │   └── merchant_, payment_, webhook_handler.go
│   ├── middleware/               # merchant_auth.go, idempotency.go
│   ├── gateway/                  # Gateway interface, mock gateway, test cards
│   ├── repository/               # Database access (GORM)
│   ├── infra/
│   │   ├── database/postgres.go
│   │   └── redis/                # Redis client and distributed lock
│   ├── httpx/                    # Gin context helpers
│   ├── logger/                   # zerolog setup and Gin logging middleware
│   ├── response/                 # Response envelope and error -> HTTP status mapping
│   └── router/router.go          # Dependency wiring and route registration
├── migrations/                   # 0001 merchant, 0002 transaction, 0003 refund
├── pkg/crypto.go                 # Shared helpers (SHA-256 hashing)
├── .air.toml                     # Live reload config
├── docker-compose.yml            # PostgreSQL and Redis for local development
└── Makefile                      # Run, compose and migration tasks
```

---

#### 5. API Reference

##### Base URL

```text
http://localhost:8080/v1
````

##### Common conventions

| Item | Detail |
| ---- | ------ |
| Auth | `/payments/*` requires header `X-API-KEY: <api_key>` of an `active` merchant (`401` if missing or invalid) |
| Idempotency | `authorize`, `charge` and `refund` require header `Idempotency-Key` (a UUID); `401` if missing |
| Success envelope | `{ "success": true, "data": { ... } }` |
| Error envelope | `{ "success": false, "error": "<message>", "data": null }` |
| Amount | Integer in the smallest currency unit (`amount: int64`) |

Request body for `POST /payments/authorize` and `POST /payments/charge`:

```json
{
  "amount": 150000,
  "currency": "THB",
  "card_number": "4242424242424242",
  "expiry_month": "12",
  "expiry_year": "2030",
  "cvv": "123",
  "description": "Order #1001"
}
```

`description` is optional; all other fields are required.

Routes: `POST /payments/authorize`, `POST /payments/charge`, `POST /payments/{transaction_id}/capture`, `POST /payments/{transaction_id}/void`, `POST /payments/{transaction_id}/refund`, and `POST /api/webhooks/payment` (gateway webhook, no API key, verified by `X-Signature`). All are under `/v1`.

Transaction status: `pending → authorized → captured → refunded`, or `failed` / `voided`.

##### 5.1 Merchant Register Flow

```mermaid
sequenceDiagram
    actor M as Merchant
    participant S as Payment Service
    participant DB as Database

    M->>S: POST /merchants/register
    S->>S: Validate request body
    S->>DB: INSERT merchant (status=pending)
    DB-->>S: merchant_id

    S->>S: Generate API Key (sk_live_...)
    S->>DB: INSERT api_key (SHA-256 hashed)
    DB-->>S: ok

    S-->>M: 201 Created
    Note over M,S: api_key shown only once

    M->>S: PATCH /merchants/activate
    S->>DB: UPDATE status=active
    DB-->>S: ok
    S-->>M: 200 OK
```

##### 5.1.1 Register Merchant

Create a new merchant account and issue API credentials.

```http
POST /merchants/register
Content-Type: application/json
```

###### Request

```json
{
  "name": "Acme Corp",
  "email": "ops@acme.com",
  "webhook_url": "https://acme.com/webhook"
}
```

###### Success Response

**201 Created**

```json
{
  "success": true,
  "data": {
    "merchant_id": "8f7f6d4e-xxxx-xxxx-xxxx-xxxxxxxxxxxx",
    "api_key": "sk_live_xxxxxxxx",
    "status": "pending"
  }
}
```

> `api_key` is returned **only once** (only its SHA-256 hash is stored) and must be stored securely by the merchant. Send it in the `X-API-KEY` header on every `/payments` request. The merchant must be `active`.

###### Error Responses

**400 Bad Request**

```json
{
  "success": false,
  "error": "invalid request body"
}
```

**406 Not Acceptable**

```json
{
  "success": false,
  "error": "merchant email already exists"
}
```

---

##### 5.1.2 Activate Merchant

Activate a merchant account that is currently in `pending` status.

```http
PATCH /merchants/activate
Content-Type: application/json
```

###### Request

```json
{
  "email": "ops@acme.com"
}
```

###### Success Response

**200 OK**

```json
{
  "success": true,
  "data": {
    "name": "Acme Corp",
    "email": "ops@acme.com",
    "status": "active"
  }
}
```

###### Error Responses

**404 Not Found**

```json
{
  "success": false,
  "error": "merchant email not found"
}
```

**406 Not Acceptable**

```json
{
  "success": false,
  "error": "merchant current status not accepted"
}
```

##### 5.2 Payment Charge Flow

The payment service supports two transaction modes to cover real-world payment scenarios:
• Authorize + Capture (2-step payment)
Used when the merchant wants to hold the cardholder’s funds first (`pending → authorized`) and capture (`authorized → captured`) the payment later after confirming the order, inventory, or service.
• Direct Charge (1-step payment)
Used when the merchant wants to charge (`pending → captured`) the card immediately without placing a hold.

The following sections describe the Authorize → Capture flow, which is commonly used in booking systems, hotel reservations, and order confirmation processes.

##### 5.2.1 Authorize (Hold)

This flow places a temporary hold on the customer’s available balance without immediately transferring funds.

```mermaid
sequenceDiagram
    actor C as Client
    participant S as Payment Service
    participant GW as Gateway Adapter
    participant PG as Payment Gateway
    participant DB as Database

    C->>S: POST /v1/payments/authorize<br/>Header: X-API-KEY, Idempotency-Key
    S->>S: Validate API Key + request body
    S->>DB: Check Idempotency-Key

    alt duplicate request
        DB-->>S: cached response
        S-->>C: same response

    else new request
        DB-->>S: not found

        S->>GW: Tokenize card data
        GW->>GW: Build tokenize payload
        GW->>GW: Generate signed headers
        GW->>PG: POST /tokenize + signed headers
        PG-->>GW: {card_token, brand, last_four}
        GW-->>S: {card_token, brand, last_four}

        S->>DB: INSERT transaction<br/>status=pending
        DB-->>S: transaction_id

        S->>GW: Authorize payment {card_token, amount, currency}
        GW->>GW: Build authorize payload
        GW->>GW: Generate signed headers
        GW->>PG: POST /authorize + signed headers

        alt gateway rejected
            PG-->>GW: {status=failed, reason=card_declined}
            GW-->>S: failed response
            S->>DB: UPDATE transaction<br/>status=failed,<br/>failed_reason
            S-->>C: 402 Payment Required

        else gateway success
            PG-->>GW: {gateway_ref, status=authorized}
            GW-->>S: success response
            S->>DB: UPDATE transaction<br/>status=authorized,<br/>gateway_ref,<br/>authorized_at=now()
            S->>DB: Save Idempotency-Key + response (background)
            S-->>C: 201 Created<br/>{transaction_id, status=authorized}
        end
    end
```

##### 5.2.2 Capture

This flow completes the actual payment after a successful authorization by transferring the held amount.

```mermaid
sequenceDiagram
    actor C as Client
    participant S as Payment Service
    participant R as Redis (Lock)
    participant GW as Payment Gateway
    participant DB as Database

    C->>S: POST /v1/payments/{transaction_id}/capture<br/>Header: X-API-KEY
    S->>S: Validate API Key

    S->>R: Acquire lock (key=lock:tx:{transaction_id}, TTL 5s)

    alt lock not acquired
        R-->>S: already locked
        S-->>C: 409 Conflict (duplicate request)
    else lock acquired
        R-->>S: lock success

        S->>DB: GET transaction by id + merchant_id
        DB-->>S: {status=authorized, gateway_ref}

        alt transaction not found or wrong merchant
            S-->>C: 404 Not Found
        else status != authorized
            S-->>C: 422 Unprocessable Entity
        else valid
            S->>GW: POST capture {gateway_ref}

            alt gateway rejected
                GW-->>S: {status=failed, reason=capture_failed}
                S->>DB: UPDATE transaction<br/>status=failed,<br/>failed_reason
                S-->>C: 402 Payment Required
            else gateway success
                GW-->>S: {status=captured}
                S->>DB: UPDATE transaction<br/>status=captured,<br/>captured_at=now()
                S-->>C: 200 OK<br/>{transaction_id, status=captured}
            end
        end

        S->>R: Release lock
    end
```

##### 5.2.3 Capture Directly

This flow charges the customer immediately without placing a temporary hold.

```mermaid
sequenceDiagram
    actor C as Client
    participant S as Payment Service
    participant GW as Payment Gateway
    participant DB as Database

    C->>S: POST /v1/payments/charge<br/>Header: X-API-KEY, Idempotency-Key
    S->>S: Validate API Key + request body
    S->>DB: Check Idempotency-Key

    alt duplicate request
        DB-->>S: cached response
        S-->>C: same response
    else new request
        DB-->>S: not found

        S->>GW: Tokenize card data
        GW-->>S: {card_token, brand, last_four}

        S->>DB: INSERT transaction<br/>status=pending
        DB-->>S: transaction_id

        S->>GW: POST charge {card_token, amount, currency}

        alt gateway rejected
            GW-->>S: {status=failed, reason=insufficient_funds}
            S->>DB: UPDATE transaction<br/>status=failed,<br/>failed_reason
            S-->>C: 402 Payment Required
        else gateway success
            GW-->>S: {gateway_ref, status=success}
            S->>DB: UPDATE transaction<br/>status=captured,<br/>gateway_ref,<br/>captured_at=now()
            S->>DB: Save Idempotency-Key + response (background)
            S-->>C: 200 OK<br/>{transaction_id, status=captured}
        end
    end
```

##### 5.3 Void / Cancel Flow

Cancels an `authorized` transaction before capture.

The service acquires a Redis lock (5s TTL) to prevent duplicate requests, then validates that the transaction is in authorized state. If valid, it calls the gateway to void the payment and updates the transaction status accordingly (voided or failed). Finally, the lock is released and the result is returned.

```mermaid
sequenceDiagram
    actor C as Client
    participant S as Payment Service
    participant R as Redis (Lock)
    participant DB as Database
    participant GW as Payment Gateway

    C->>S: POST /v1/payments/{transaction_id}/void<br/>Header: X-API-KEY
    S->>S: Validate API Key

    S->>R: Acquire lock (lock:tx:{transaction_id})

    alt lock not acquired
        R-->>S: already locked
        S-->>C: 409 Conflict (duplicate request)
    else lock acquired
        R-->>S: lock success
        Note over S,R: defer Release lock (runs on all paths below)

        S->>DB: GET transaction<br/>WHERE id = ? AND merchant_id = ?
        DB-->>S: result

        alt transaction not found or status != authorized (including voided / captured)
            S-->>C: 422 Unprocessable (transaction status not voidable)
        else status = authorized
            S->>GW: POST void {gateway_ref}

            alt gateway rejected
                GW-->>S: {status=failed, reason}
                S->>DB: UPDATE transaction<br/>status=failed, failed_reason<br/>WHERE status=authorized
                S-->>C: 402 Payment Required
            else success
                GW-->>S: {status=voided}
                S->>DB: UPDATE transaction<br/>status=voided<br/>WHERE status=authorized
                DB-->>S: ok
                S-->>C: 200 OK {transaction_id, status=voided}
            end
        end
    end
```

##### 5.4 Refund Flow

Refunds a `captured` transaction asynchronously.

The service validates the request and uses idempotency (PostgreSQL) + a Redis lock to prevent duplicate refunds. It then calls the gateway to initiate the refund and stores a refund record with processing status. The final result is updated later via webhook from the gateway.

```mermaid
sequenceDiagram
    actor C as Client
    participant S as Payment Service
    participant R as Redis (Lock)
    participant DB as Database
    participant GW as Payment Gateway

    C->>S: POST /v1/payments/{transaction_id}/refund<br/>Header: X-API-KEY, Idempotency-Key
    S->>S: Validate API Key

    S->>DB: Check Idempotency-Key

    alt duplicate request
        DB-->>S: cached response
        S-->>C: same response
    else new request
        DB-->>S: not found

        S->>R: Acquire lock (lock:tx:{transaction_id})

        alt lock not acquired
            R-->>S: already locked
            S-->>C: 409 Conflict (duplicate request)
        else lock acquired
            R-->>S: lock success
            Note over S,R: defer Release lock (runs on all paths below)

            S->>DB: GET transaction<br/>WHERE id = ? AND merchant_id = ?
            DB-->>S: result

            alt transaction not found
                S-->>C: 404 Not Found
            else status = refunded
                S-->>C: 409 Conflict (already refunded)
            else status != captured
                S-->>C: 422 Unprocessable (invalid state for refund)
            else status = captured
                S->>GW: POST refund {gateway_ref, amount}

                alt gateway rejected
                    GW-->>S: {status=failed, reason}
                    S-->>C: 402 Payment Required
                else accepted
                    GW-->>S: {refund_ref, status=processing}

                    S->>DB: UPDATE transaction<br/>status=refunded<br/>WHERE status=captured
                    S->>DB: INSERT refund record<br/>{refund_ref, status=processing}
                    DB-->>S: ok

                    S->>DB: Save Idempotency-Key + response (background)

                    S-->>C: 200 OK {refund_id, status=processing}
                end
            end
        end
    end

    Note over S,GW: async processing

    GW->>S: POST /v1/api/webhooks/payment {event=refund.completed}
    S->>S: Verify HMAC Signature
    S->>DB: UPDATE refund (status=completed)
    S-->>GW: 200 OK
```

##### 5.5 Webhook / Callback Flow

Handles asynchronous updates from the payment gateway (e.g. refund completion).

The service verifies the HMAC signature to ensure the request is trusted, then checks idempotency (PostgreSQL) to avoid processing duplicate events. It updates the corresponding record (e.g. refund status) in the database and returns a success response. After that, the event is forwarded to the merchant’s webhook endpoint with up to 3 in-process retries (exponential backoff with jitter) on failure. Retries are not persisted, so they are lost if the service restarts. Unknown events and unknown `refund_ref` values are logged and acknowledged with `200 OK`.

```mermaid
sequenceDiagram
    participant GW as Payment Gateway
    participant S as Payment Service
    participant DB as Database
    actor M as Merchant

    GW->>S: POST /v1/api/webhooks/payment<br/>Header: X-Signature (HMAC-SHA256 hex of body)<br/>{event=refund.completed, refund_ref, gateway_ref, status}

    S->>S: Verify HMAC Signature

    alt Signature invalid
        S-->>GW: 401 Unauthorized
    else Signature valid

        S->>DB: Check webhook idempotency (refund_ref)

        alt duplicate webhook
            DB-->>S: already processed
            S-->>GW: 200 OK
        else new webhook
            DB-->>S: not found

            S->>DB: GET refund by refund_ref
            DB-->>S: result

            alt refund not found
                S->>S: log error (unknown refund_ref)
                S-->>GW: 200 OK (prevent gateway retry loop)
            else already final state (completed / failed)
                S->>DB: Save webhook idempotency (24h)
                S-->>GW: 200 OK
            else valid transition (processing → completed)
                S->>DB: UPDATE refund status=completed<br/>WHERE status=processing
                DB-->>S: ok

                S->>DB: Save webhook idempotency (24h)
                S-->>GW: 200 OK

                Note over S,M: async — notify merchant via registered webhook_url

                S->>M: POST {merchant webhook_url}<br/>{event, refund_id, status=completed, amount}

                alt merchant webhook success
                    M-->>S: 200 OK
                else merchant webhook fails (timeout / 5xx)
                    S->>S: In-process retry<br/>(exponential backoff + jitter, max 3 attempts)
                    S->>M: POST webhook (retry)
                    M-->>S: 200 OK
                end
            end
        end
    end
```
