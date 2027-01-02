module program-runtime/tests/mb5integration

go 1.26.0

require (
	connectrpc.com/connect v1.19.2
	github.com/go-chi/chi/v5 v5.5.0
	github.com/vrooli/api-core v0.0.0
	github.com/vrooli/cli-core v0.0.0
	github.com/vrooli/repo-contract-go v0.0.0
	github.com/vrooli/vrooli/packages/proto v0.0.0
	program-runtime v0.0.0
)

require (
	buf.build/go/protovalidate v1.3.0 // indirect
	cel.dev/expr v0.25.3 // indirect
	github.com/antlr4-go/antlr/v4 v4.13.1 // indirect
	github.com/google/cel-go v0.30.0 // indirect
	github.com/vrooli/vrooli-cli-go v0.0.0 // indirect
	go.yaml.in/yaml/v3 v3.0.6 // indirect
	golang.org/x/exp v0.0.0-20261109185158-a52e3aef5920 // indirect
	google.golang.org/genproto/googleapis/api v0.0.0-20261110000943-09e21b237f2c // indirect
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261110000943-09e21b237f2c // indirect
)

require (
	buf.build/gen/go/bufbuild/protovalidate/protocolbuffers/go v1.36.11-20260709200747-435963d16310.1 // indirect
	github.com/bmatcuk/doublestar/v4 v4.10.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/felixge/httpsnoop v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/gorilla/handlers v1.5.2 // indirect
	github.com/gorilla/mux v1.8.1 // indirect
	github.com/gorilla/websocket v1.5.3 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/mfridman/interpolate v0.2.0 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/pressly/goose/v3 v3.30.2 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/santhosh-tekuri/jsonschema/v5 v5.3.1 // indirect
	github.com/sirupsen/logrus v1.10.2 // indirect
	github.com/sony/gobreaker/v2 v2.3.0 // indirect
	github.com/vrooli/binaryfetch v0.0.0 // indirect
	github.com/vrooli/envkit-go v0.0.0 // indirect
	github.com/vrooli/platform-go v0.0.0 // indirect
	github.com/vrooli/pyenv-go v0.0.0 // indirect
	github.com/vrooli/vrooli v3.2.0+incompatible // indirect
	github.com/vrooli/vrooli/scenarios/device-control/api v0.0.0
	go.uber.org/multierr v1.11.0 // indirect
	golang.org/x/mod v0.42.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
	golang.org/x/text v0.44.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
	modernc.org/libc v1.80.2 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.62.0 // indirect
)

replace program-runtime => ../..

replace github.com/vrooli/api-core => ../../../../../packages/api-core

replace github.com/vrooli/binaryfetch => ../../../../../packages/binaryfetch

replace github.com/vrooli/cli-core => ../../../../../packages/cli-core

replace github.com/vrooli/envkit-go => ../../../../../packages/envkit-go

replace github.com/vrooli/platform-go => ../../../../../packages/platform-go

replace github.com/vrooli/pyenv-go => ../../../../../packages/pyenv-go

replace github.com/vrooli/repo-contract-go => ../../../../../packages/repo-contract-go

replace github.com/vrooli/vrooli => ../../../../../

replace github.com/vrooli/vrooli/packages/proto => ../../../../../packages/proto

replace github.com/vrooli/vrooli/scenarios/device-control/api => ../../../../device-control/api

replace github.com/vrooli/vrooli-cli-go => ../../../../../packages/vrooli-cli-go
