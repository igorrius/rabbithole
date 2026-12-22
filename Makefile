.PHONY: build web go vscode test dist clean

build: web go

web:
	cd web && npm ci && npm run build && touch dist/.gitkeep

go:
	go build -o bin/rabbithole ./cmd/rabbithole

# The extension for VS Code, bin/rabbithole-vscode.vsix: make vscode VERSION=v1.2.3
vscode:
	mkdir -p bin && cp LICENSE vscode/LICENSE
	cd vscode && npm ci --ignore-scripts && npm test && npm run package -- $(patsubst v%,%,$(or $(VERSION),v0.0.0)) -o ../bin/rabbithole-vscode.vsix

test:
	go test ./...
	cd web && npm test

# Release archives for every supported platform: make dist VERSION=v1.2.3
dist: web vscode
	./scripts/dist.sh "$(VERSION)"

clean:
	rm -rf bin web/node_modules vscode/node_modules vscode/out
	find web/dist -mindepth 1 ! -name .gitkeep -delete
