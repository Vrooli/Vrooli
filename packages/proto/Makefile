.PHONY: generate gen-code descriptor gen-manifests lint format breaking verify-committed-gen clean clean-staging cleanup refresh-vendor

SCENARIO_ARGS := $(foreach scenario,$(SCENARIO),--scenario $(scenario))
PROTO_GOFLAGS ?= -mod=mod -buildvcs=false

generate:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen generate $(SCENARIO_ARGS)

gen-code:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen gen-code $(SCENARIO_ARGS)

descriptor:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen descriptor

gen-manifests:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen gen-manifests $(SCENARIO_ARGS)

lint:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen lint

format:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen format

breaking:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen breaking --scenario $(SCENARIO)

verify-committed-gen:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen verify

clean:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen clean

clean-staging:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen clean-staging

cleanup:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen cleanup --dry-run

refresh-vendor:
	GOFLAGS="$(PROTO_GOFLAGS)" go run ./cmd/protogen refresh-vendor
