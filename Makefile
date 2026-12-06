IMAGE ?= yubi-bond-pricer

.PHONY: run test docker-test bench build verify xcheck clean

# One command: build the container, run the sample pricing + benchmark end to end.
# Results land in ./out (results.json, BENCHMARKS.md).
run:
	docker build --target runtime -t $(IMAGE) .
	mkdir -p out
	docker run --rm -v "$(CURDIR)/out:/out" $(IMAGE)

# Unit, edge-case and invariant tests on the host toolchain.
test:
	go vet ./...
	go test ./... -count=1

# Same tests, inside the pinned Go toolchain image.
docker-test:
	docker build --target test -t $(IMAGE)-test .

# Benchmark only (host toolchain).
bench:
	go run ./src/cmd/bondpricer bench -out out/BENCHMARKS.md

build:
	go build -o bondpricer ./src/cmd/bondpricer

# From a fresh clone: build, test, run, time it, check submission rules.
verify:
	bash scripts/verify.sh

# Optional: cross-check against QuantLib (pip install QuantLib). Not part of the graded run.
xcheck:
	go build -o /tmp/xcheck ./scripts/xcheck
	go build -o /tmp/bondpricer ./src/cmd/bondpricer
	python3 scripts/xcheck/compare_quantlib.py

clean:
	rm -rf out bondpricer
