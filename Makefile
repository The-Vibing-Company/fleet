.PHONY: web build build-go build-agents ha-addon install-server test clean

BIN_DIR := bin
DL_DIR := data/downloads

web:
	cd web && npm install && npm run build

build: web build-go

build-go:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN_DIR)/fleetd ./cmd/fleetd
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN_DIR)/fleet-agent ./cmd/fleet-agent
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN_DIR)/fleet-mcp ./cmd/fleet-mcp
	CGO_ENABLED=0 go build -ldflags="-s -w" -o $(BIN_DIR)/fleet-sim-mcu ./cmd/fleet-sim-mcu

build-agents:
	@mkdir -p $(DL_DIR)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o $(DL_DIR)/fleet-agent-linux-amd64 ./cmd/fleet-agent
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o $(DL_DIR)/fleet-agent-linux-arm64 ./cmd/fleet-agent
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -ldflags="-s -w" -o $(DL_DIR)/fleet-agent-darwin-amd64 ./cmd/fleet-agent
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -ldflags="-s -w" -o $(DL_DIR)/fleet-agent-darwin-arm64 ./cmd/fleet-agent
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o $(DL_DIR)/fleet-agent-windows-amd64.exe ./cmd/fleet-agent
	cp -f scripts/flash-rpi-agent.sh $(DL_DIR)/flash-rpi-agent.sh

ha-addon: build-agents
	@mkdir -p fleet-addon/bins/downloads
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o fleet-addon/bins/fleetd-linux-arm64 ./cmd/fleetd
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o fleet-addon/bins/fleetd-linux-amd64 ./cmd/fleetd
	cp -f $(DL_DIR)/* fleet-addon/bins/downloads/

install-server:
	./scripts/install-server.sh

test:
	go test -race ./...

clean:
	rm -rf $(BIN_DIR) web/dist
