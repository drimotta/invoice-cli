# SPDX-License-Identifier: GPL-3.0-only
.PHONY: test
test:
	go vet ./...
	@unformatted=`gofmt -l .`; if [ -n "$$unformatted" ]; then echo "gofmt: $$unformatted"; exit 1; fi
	go test ./...

# The binary the Debian 12 server runs. Pure Go, so no cross toolchain.
.PHONY: linux
linux:
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o dist/linux-amd64/invoice ./cmd/invoice
