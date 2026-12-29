module github.com/vrooli/vrooli/packages/agentmanager-client-go

go 1.26.0

require (
	connectrpc.com/connect v1.19.2
	github.com/vrooli/api-core v0.0.0
	github.com/vrooli/vrooli/packages/proto v0.0.0
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.11-20251209175733-2a1774d88802.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/santhosh-tekuri/jsonschema/v5 v5.3.1 // indirect
	github.com/vrooli/cli-core v0.0.0 // indirect
	github.com/vrooli/envkit-go v0.0.0 // indirect
	github.com/vrooli/repo-contract-go v0.0.0 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20260526163538-3dc84a4a5aaa // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/vrooli/api-core => ../api-core

replace github.com/vrooli/vrooli/packages/proto => ../proto

replace github.com/vrooli/cli-core => ../cli-core

replace github.com/vrooli/envkit-go => ../envkit-go

replace github.com/vrooli/repo-contract-go => ../repo-contract-go
