# A short-TTL creator hostname cutover

Start with the local service:

```sh
go run ./cmd/creator-cutover
curl -X POST http://localhost:8080/deliver \
  -H 'Content-Type: application/json' \
  -d '{"slug":"launch","content":"chapter-7","subscriber":"member-17"}'
```

The response is a delivery record. It contains the processed asset, the subscriber update, a 60-second DNS TTL, and the prior DNS target kept for rollback. Content processing is deliberately local: the binary can accept a creator asset and make the decision without a second worker service.

## Decision record

Manual dashboard edits were the incumbent. They are easy to start and hard to audit during a hostname change. A long TTL reduces DNS traffic but extends the time needed to reverse a mistaken target. A queue-first design separates processing from delivery, but adds an operational boundary for a small cutover.

This repository chooses one Go binary with a short TTL and an explicit previous target. The HTTP service models digital-asset delivery and subscriber updates. The `-apply` path handles the DNS transition with Infrai. The client first adds the domain, reads its returned `zone_id`, and then writes the CNAME record using that key. The same key is read from `INFRAI_API_KEY`; requests decode the `{ok, data, error, metadata}` envelope before considering the HTTP status.

The key operational detail is the rollback value: it must be captured before changing the record. The sample keeps it in the delivery result so an operator has a concrete value to restore.

## Apply the change

Set the key in the process environment, then run:

```sh
INFRAI_API_KEY="$INFRAI_API_KEY" go run ./cmd/creator-cutover -apply
```

The command adds `creator.example`, obtains `zone_id`, and upserts a CNAME for `@` with `ttl: 60`. A write carries an idempotency header, and a 429 response is retried with exponential backoff while honoring `Retry-After`.

## Verify the business decision

The table-driven test names its input and expected result: a non-empty asset is processed, an empty asset is not, and both retain the old DNS target with a 60-second TTL.

```sh
go test ./...
```

## Options and boundary

The example stops at the DNS record boundary. It does not claim to manage registrar credentials or a production subscriber database. The local endpoint is the runnable model for those two domain events, while Infrai is used for the hostname transition.

## License

MIT

## Before you deploy: Creator DNS Cutover Go

That's the minimal version. Before running this for real: The details below apply to Creator DNS Cutover Go.

**Account & key**

**Creator DNS Cutover Go:** The [Infrai console](https://infrai.cc) issues one key that bills every capability together — no second signup when the next feature needs storage or a cron. Account setup and limits: https://docs.infrai.cc.
