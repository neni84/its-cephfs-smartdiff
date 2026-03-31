COMPOSE ?= docker compose
PROJECT_ROOT := $(CURDIR)
TEST_WORKDIR ?= $(CURDIR)/.tmp/test-artifacts
LOCAL_BIN := $(TEST_WORKDIR)/its-cephfs-smartdiff
TMP_BIN := $(PROJECT_ROOT)/bin/its-cephfs-smartdiff

.PHONY: prep-workdir up down build test logs shell-tester

prep-workdir:
	mkdir -p $(TEST_WORKDIR)

up: prep-workdir
	TEST_WORKDIR=$(TEST_WORKDIR) $(COMPOSE) up -d ceph ceph-init tester

down:
	TEST_WORKDIR=$(TEST_WORKDIR) $(COMPOSE) down -v --remove-orphans

build: prep-workdir
	mkdir -p $(PROJECT_ROOT)/bin
	if command -v go >/dev/null 2>&1; then \
		go build -buildvcs=false -o $(TMP_BIN) ./cmd/its-cephfs-smartdiff; \
	else \
		docker run --rm -v "$(PROJECT_ROOT):/src" -w /src golang:1.23-bookworm \
			go build -buildvcs=false -o /src/bin/its-cephfs-smartdiff ./cmd/its-cephfs-smartdiff; \
	fi
	cp -f $(TMP_BIN) $(LOCAL_BIN)
	TEST_WORKDIR=$(TEST_WORKDIR) $(COMPOSE) build its-cephfs-smartdiff tester

test: build up
	TEST_WORKDIR=$(TEST_WORKDIR) $(COMPOSE) exec tester /workspace/scripts/run-functional-tests.sh

logs:
	TEST_WORKDIR=$(TEST_WORKDIR) $(COMPOSE) logs -f ceph

shell-tester:
	TEST_WORKDIR=$(TEST_WORKDIR) $(COMPOSE) exec tester bash

