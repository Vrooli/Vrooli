module github.com/vrooli/scenarios/api-library/api

go 1.26.12

require (
	github.com/google/uuid v1.6.0
	github.com/gorilla/mux v1.8.1
	github.com/lib/pq v1.10.9
	github.com/redis/go-redis/v9 v9.20.1
	github.com/rs/cors v1.11.0
	github.com/vrooli/api-core v0.0.0
	github.com/vrooli/cli-core v0.0.0
)

require (
	github.com/vrooli/ai-go v0.0.0 // indirect
	github.com/vrooli/platform-go v0.0.0 // indirect
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.11-20251209175733-2a1774d88802.1 // indirect
	connectrpc.com/connect v1.19.2 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/mfridman/interpolate v0.2.0 // indirect
	github.com/pressly/goose/v3 v3.30.2 // indirect
	github.com/santhosh-tekuri/jsonschema/v5 v5.3.1 // indirect
	github.com/vrooli/envkit-go v0.0.0 // indirect
	github.com/vrooli/mcp-registry v0.0.0
	github.com/vrooli/repo-contract-go v0.0.0 // indirect
	github.com/vrooli/searchregister-go v0.0.0
	github.com/vrooli/vrooli/packages/proto v0.0.0 // indirect
	go.uber.org/atomic v1.11.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/vrooli/api-core => ../../../packages/api-core

replace github.com/vrooli/repo-contract-go => ../../../packages/repo-contract-go

replace github.com/vrooli/cli-core => ../../../packages/cli-core

replace github.com/vrooli/vrooli/packages/proto => ../../../packages/proto

replace github.com/vrooli/envkit-go => ../../../packages/envkit-go

replace github.com/vrooli/searchregister-go => ../../../packages/searchregister-go

replace github.com/vrooli/ai-go => ../../../packages/ai-go

replace github.com/vrooli/platform-go => ../../../packages/platform-go

replace github.com/vrooli/mcp-registry => ../../../packages/mcp-registry
