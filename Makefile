.PHONY: tidy build-ui build-linux dev-go dev-ui test clean

tidy:
	go mod tidy

build-ui:
	cd web && npm install && npm run build

VERSION ?= v1.0.1

build-linux: build-ui
	mkdir -p dist
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o dist/vxpanel-linux-amd64 ./cmd/vxpanel
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w -X main.Version=$(VERSION)" -o dist/vxpanel-linux-arm64 ./cmd/vxpanel

dev-go:
	VXPANEL_DB_PATH=./tmp-vxpanel.db VXPANEL_PORT=8443 VXPANEL_INSECURE_HTTP=true go run ./cmd/vxpanel serve

dev-ui:
	cd web && npm run dev

test:
	go test -v ./...

clean:
	rm -rf dist/ web/dist/* tmp-vxpanel.db*
	touch web/dist/.keep
