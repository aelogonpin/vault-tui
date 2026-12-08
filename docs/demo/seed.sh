#!/bin/sh
# Fake demo data only. Nothing here is real.
set -e
export VAULT_ADDR=http://127.0.0.1:18300 VAULT_TOKEN=root
until curl -sf $VAULT_ADDR/v1/sys/health >/dev/null; do sleep 0.3; done
vault secrets disable secret >/dev/null
for m in acme globex initech; do vault secrets enable -path=$m kv-v2 >/dev/null; done
vault secrets enable -path=legacy -version=1 kv >/dev/null

vault kv put acme/apps/web/config DATABASE_URL="postgres://app:demo-only@db.acme.example:5432/web" LOG_LEVEL=info >/dev/null
vault kv put acme/apps/web/config DATABASE_URL="postgres://app:demo-only@db.acme.example:5432/web" LOG_LEVEL=debug >/dev/null
printf '%s' '{"DATABASE_URL":"postgres://app:demo-only@db.acme.example:5432/web","LOG_LEVEL":"info","MAX_CONNECTIONS":50,"FEATURE_FLAGS":{"new_checkout":true,"beta_search":false}}' | vault kv put acme/apps/web/config - >/dev/null
vault kv put acme/apps/web/smtp HOST=smtp.acme.example USER=noreply PASSWORD=demo-smtp-pass >/dev/null
vault kv put acme/apps/worker/queue REDIS_URL="redis://cache.acme.example:6379/0" CONCURRENCY=8 >/dev/null
vault kv put acme/infra/registry USERNAME=robot-ci TOKEN=demo-registry-token >/dev/null
vault kv put globex/payments/gateway API_KEY=sk_test_demo_1234567890 WEBHOOK_SECRET=whsec_demo >/dev/null
vault kv put globex/payments/fraud THRESHOLD=0.85 >/dev/null
vault kv put initech/reports/s3 BUCKET=initech-reports REGION=eu-west-1 >/dev/null

vault auth enable -path=globex approle >/dev/null
echo seeded
