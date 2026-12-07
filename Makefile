# The SDK's tasks. `make test` is the gate.
IMAGE ?= pdigger-outdoors-sdk-go-test
STATICCHECK ?= honnef.co/go/tools/cmd/staticcheck@2026.2.2
DOCKER_BUILD_FLAGS ?=
DOCKER_RUN_FLAGS ?=

.PHONY: test image test-local lint docs clean

## test: everything in Docker with no network: format, vet, race detector, 100 % of the statements, examples, documents
##       (make test DOCKER_BUILD_FLAGS=--no-cache rebuilds the image from nothing)
test: image
	docker run --rm --network none $(DOCKER_RUN_FLAGS) $(IMAGE)

image:
	docker build $(DOCKER_BUILD_FLAGS) -t $(IMAGE) -f Dockerfile.test .

## test-local: the same with your own Go (1.23 or newer)
test-local:
	sh scripts/test.sh

## lint: gofmt, go vet and staticcheck (which is fetched) in the three modules
lint:
	@test -z "$$(gofmt -l .)" || { echo "gofmt -l:"; gofmt -l .; exit 1; }
	go vet ./... && (cd examples && go vet ./...) && (cd tools && go vet ./...)
	go run $(STATICCHECK) ./... && (cd examples && go run $(STATICCHECK) ./...) && (cd tools && go run $(STATICCHECK) ./...)

## docs: the API reference as text, from the doc comments, in api-reference/
docs:
	mkdir -p api-reference
	go doc -all . > api-reference/pdiggeroutdoors.txt
	go doc -all ./outdoorstest > api-reference/outdoorstest.txt

## clean: removes the coverage profile and the API reference
clean:
	rm -f cover.out api-reference/pdiggeroutdoors.txt api-reference/outdoorstest.txt
