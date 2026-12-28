.PHONY: check test build demo
check:
	go vet ./...
	@test -z "$$(gofmt -l .)" || { gofmt -l .; exit 1; }
	for f in web/*.js; do node --check $$f || exit 1; done
test:
	go test -race ./...
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o pk95ticket .
demo:
	PK95_DEMO=1 PK95TICKET_LISTEN=127.0.0.1:8097 go run .
