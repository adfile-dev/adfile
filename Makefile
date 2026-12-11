.PHONY: build test lint generate

build: generate
	go build -o _bin/ad ./cmd/ad

test: generate
	go test ./...

lint:
	go vet ./...
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

_bin:
	mkdir -p _bin

# A package's hooks are a struct in its <name>_trace.go, and what calls
# them is generated beside it, in <name>_trace_gtrace.go, which is
# committed: `go install` builds what the repository has.
gtrace_sources := $(shell find . -name '*_trace.go' -not -name '*_gtrace.go')
gtrace_targets := $(patsubst %_trace.go,%_trace_gtrace.go,$(gtrace_sources))

# gtrace is a generator only: nothing in the module imports it, so it is
# installed by its version, whatever go.mod has.
gtrace_version := v0.7.0
_bin/gtrace: | _bin
	GOBIN=$(CURDIR)/_bin go install github.com/gobwas/gtrace/cmd/gtrace@$(gtrace_version)

$(gtrace_targets): %_trace_gtrace.go: %_trace.go | _bin/gtrace
	PATH=$(CURDIR)/_bin:$(PATH) go generate -run gtrace $<

generate: $(gtrace_targets)
