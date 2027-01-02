.PHONY: build check test
build:
	cd cli && go build -o /dev/null .

test:
	cd cli && go test ./...

check: test
	cd cli && go vet ./...
