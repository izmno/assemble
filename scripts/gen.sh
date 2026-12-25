#!/usr/bin/env bash
# Regenerate OpenAPI servers and the sqlc query layer.
set -euo pipefail

cd "$(dirname "$0")/.."

oapi="github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0"
sqlc="github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1"

go run "$oapi" --config services/gateway/oapi-codegen.yaml api/gateway.yaml
go run "$oapi" --config services/accounts/oapi-codegen.yaml api/accounts.yaml
go run "$oapi" --config services/stations/oapi-codegen.yaml api/stations.yaml
go run "$oapi" --config services/board/oapi-codegen.yaml api/board.yaml
go run "$oapi" --config services/artifacts/oapi-codegen.yaml api/artifacts.yaml
go run "$sqlc" generate
