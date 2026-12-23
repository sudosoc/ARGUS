BIN     := bin/argus
LDFLAGS := -s -w -buildid=

.PHONY: update build install test sites linux-amd64 linux-arm64 clean

build:
	go mod tidy
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/argus

update:
	bash ./update.sh

install:
	bash ./install.sh

test:
	go vet ./... && go test -race ./...

sites:
	sh scripts/update-sites.sh   # rebuild the embedded username-site list (needs network)

# Cross-compile Linux binaries from any OS (single static file each).
linux-amd64:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o bin/argus-linux-amd64 ./cmd/argus

linux-arm64:
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o bin/argus-linux-arm64 ./cmd/argus

clean:
	rm -rf bin reports out
