.PHONY: build web go test dist clean

build: web go

web:
	cd web && npm ci && npm run build && touch dist/.gitkeep

go:
	go build -o bin/rabbithole ./cmd/rabbithole

test:
	go test ./...
	cd web && npm test

# Release archives for every supported platform: make dist VERSION=v1.2.3
dist: web
	./scripts/dist.sh "$(VERSION)"

clean:
	rm -rf bin web/node_modules
	find web/dist -mindepth 1 ! -name .gitkeep -delete
