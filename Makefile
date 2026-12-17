.PHONY: dev test build app
dev:
	go run .
test:
	go test -race ./...
	go vet ./...
build:
	go build -o bin/tex2docx .
app:
	cd ../tex2docx-web && pnpm install --frozen-lockfile && pnpm build
	WEB_DIST="$(abspath ../tex2docx-web/dist)" go run .
