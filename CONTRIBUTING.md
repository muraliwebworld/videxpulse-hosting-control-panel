# Contributing to VidexPulse (vxpanel)

Thank you for your interest in contributing to **VidexPulse (`vxpanel`)**! We welcome bug reports, feature suggestions, documentation improvements, and pull requests from the community.

- **Repository:** https://github.com/muraliwebworld/videxpulse-hosting-control-panel
- **Documentation:** https://www.videxpulse.com/products/control-panel/docs
- **Community Forum:** https://www.videxpulse.com/community
- **Support:** https://www.videxpulse.com/support

---

## Code of Conduct

This project and everyone participating in it is governed by our [Code of Conduct](CODE_OF_CONDUCT.md). By participating, you are expected to uphold this code.

---

## Getting Started (Local Development)

### Prerequisites
- **Go** `1.23+`
- **Node.js** `20+` (with `npm`)
- **Docker** (optional, for testing stack provisioning on Linux)

### 1. Fork & Clone
```bash
git clone https://github.com/muraliwebworld/videxpulse-hosting-control-panel.git
cd videxpulse-hosting-control-panel
```

### 2. Build Frontend UI (`web/`)
The React + TypeScript + Tailwind UI is compiled into `web/dist` and embedded into the Go binary via `//go:embed`:
```bash
cd web
npm install
npm run build
cd ..
```

### 3. Build & Test Go Backend
```bash
go test ./...
CGO_ENABLED=0 go build -o dist/vxpanel ./cmd/vxpanel
```

For cross-compiling Linux release binaries:
```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w -X main.Version=dev" -o dist/vxpanel-linux-amd64 ./cmd/vxpanel
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w -X main.Version=dev" -o dist/vxpanel-linux-arm64 ./cmd/vxpanel
```

---

## Pull Request Guidelines

1. **Create a focused branch** from `main` (e.g., `fix/caddy-route-sync` or `feat/php-8.6-support`).
2. **Keep changes clean and minimal:** Follow existing Go (`gofmt`) and TypeScript/React conventions, avoid duplicate logic, and preserve existing comments/docstrings.
3. **Verify before opening a PR:**
   - Run `cd web && npm run build` with zero TypeScript or Vite errors.
   - Run `go test ./...` and verify `CGO_ENABLED=0` builds succeed.
4. **Describe your changes clearly:** Explain *what* changed, *why*, and how you tested it.
5. **Licensing:** By submitting a pull request, you agree that your contributions will be licensed under the project's [LICENSE.md](LICENSE.md).
