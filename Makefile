.PHONY: build check
build:
	go build -trimpath -o bin/reconciliarr ./cmd/reconciliarr

check: build
	go mod verify
	go mod tidy -diff
	@files=$$(gofmt -l cmd internal) && { [ -z "$$files" ] || { echo "Needs gofmt: $$files"; exit 1; }; }
	go vet ./...
