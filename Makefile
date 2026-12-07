# stocky-cli build helpers. Recipe lines start with a tab.
# Single source of truth for the version: cmd/stocky/main.go (var version).
VERSION ?= $(shell sed -n 's/^var version = "\([^"]*\)"/\1/p' cmd/stocky/main.go)
LDFLAGS := -s -w -X main.version=$(VERSION)
BUILD   := CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)"

.PHONY: print-version build build-share test gallery dist clean

print-version:
	@echo $(VERSION)

build:
	$(BUILD) -o stocky ./cmd/stocky

build-share:
	$(BUILD) -o stocky-share ./cmd/stocky-share

test:
	go vet ./...
	go test -race -count=1 ./...

gallery:
	go run ./internal/render/cmd/gallery -out docs/screenshots

dist:
	mkdir -p dist
	GOOS=linux   GOARCH=amd64          $(BUILD) -o dist/stocky-linux-amd64 ./cmd/stocky
	GOOS=linux   GOARCH=arm64          $(BUILD) -o dist/stocky-linux-arm64 ./cmd/stocky
	GOOS=linux   GOARCH=arm   GOARM=7  $(BUILD) -o dist/stocky-linux-armv7 ./cmd/stocky
	GOOS=linux   GOARCH=arm   GOARM=6  $(BUILD) -o dist/stocky-linux-armv6 ./cmd/stocky
	GOOS=linux   GOARCH=386            $(BUILD) -o dist/stocky-linux-386 ./cmd/stocky
	GOOS=darwin  GOARCH=amd64          $(BUILD) -o dist/stocky-darwin-amd64 ./cmd/stocky
	GOOS=darwin  GOARCH=arm64          $(BUILD) -o dist/stocky-darwin-arm64 ./cmd/stocky
	GOOS=windows GOARCH=amd64          $(BUILD) -o dist/stocky-windows-amd64.exe ./cmd/stocky
	GOOS=windows GOARCH=arm64          $(BUILD) -o dist/stocky-windows-arm64.exe ./cmd/stocky
	GOOS=linux   GOARCH=amd64          $(BUILD) -o dist/stocky-share-linux-amd64 ./cmd/stocky-share
	GOOS=linux   GOARCH=arm64          $(BUILD) -o dist/stocky-share-linux-arm64 ./cmd/stocky-share
	cd dist && LC_ALL=C sha256sum stocky-* > SHA256SUMS

clean:
	go clean
	$(RM) stocky stocky.exe stocky-share
	$(RM) -r dist release
