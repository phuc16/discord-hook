.PHONY: build run fetch morning evening test clean docker

build:
	go build -o bin/discord-hook ./cmd/discord-hook

run: build
	./bin/discord-hook -config config.yaml

fetch: build
	./bin/discord-hook -config config.yaml -run fetch

morning: build
	./bin/discord-hook -config config.yaml -run morning

evening: build
	./bin/discord-hook -config config.yaml -run evening

test:
	go test ./...

clean:
	rm -rf bin/ data/

docker:
	docker build -t discord-hook .
