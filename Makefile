.PHONY: build run test check download-models clean client

BINARY := bin/novabot
CLIENT_BINARY := bin/novabot-client

build:
	mkdir -p bin
	CGO_ENABLED=1 go build -o $(BINARY) ./cmd/novabot

client:
	mkdir -p bin
	CGO_ENABLED=1 go build -o $(CLIENT_BINARY) ./cmd/novabot-client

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
