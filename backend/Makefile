.PHONY: run test build tidy
tidy:  ; go mod tidy
run:   ; go run ./cmd/api
test:  ; go test ./...
build: ; CGO_ENABLED=0 go build -trimpath -o bin/api ./cmd/api
