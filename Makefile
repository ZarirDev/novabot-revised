.PHONY: build run test check download-models clean

BINARY := bin/novabot

build:
	mkdir -p bin
	CGO_ENABLED=1 go build -o $(BINARY) ./cmd/novabot

run: build
	./$(BINARY) -config ./config.yaml

check: build
	./$(BINARY) -config ./config.yaml -check

test:
	go test -v ./...

download-models:
	chmod +x scripts/download_models.sh
	./scripts/download_models.sh

clean:
	rm -rf bin
