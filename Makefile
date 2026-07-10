BINARY := tfaitui
CMD    := ./cmd/tfaitui

.PHONY: build install test

# compile the binary into ./tfaitui
build:
	go build -o $(BINARY) $(CMD)

# install tfaitui into $GOBIN (~/go/bin)
install:
	go install $(CMD)

# run the test suite
test:
	go test ./...
