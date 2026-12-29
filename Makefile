.PHONY: dev prod cover

# The version of a production build: the tag of the commit, or the last
# tag with the distance to it. A release sets VERSION to its tag.
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

# The development build uses its own database in the project root.
DEV_DB := $(CURDIR)/planus-dev.db

dev:
	go build -gcflags="all=-N -l" -ldflags="-X 'main.devDatabase=$(DEV_DB)'" -o bin/planus-dev ./src

prod:
	go build -trimpath -ldflags="-s -w -X 'main.version=$(VERSION)'" -o bin/planus ./src

# Fail when a test fails or when one statement has no test. The grep
# finds the blocks that no test ran: the percentage rounds them away.
cover:
	go test -coverprofile=cover.out ./...
	@! grep ' 0$$' cover.out
