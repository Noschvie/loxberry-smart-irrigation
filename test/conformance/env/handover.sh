#!/bin/sh
# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service
#
# Handover test (plan 5.9): Node -> Go -> Node -> Go on the same data
# volumes, starting from a copy of the anonymised database. Each phase runs
# TestHandover against the backend that is up at that moment; the two
# backends never run at the same time.
#
#   test/conformance/env/handover.sh            # build images, run, clean up
#   HANDOVER_NO_BUILD=1 test/conformance/env/handover.sh   # images exist
#
# Run from the repository root. DOCKER (default "docker") can be set to
# "sudo docker". State of the phases goes to HANDOVER_DIR (default: a
# temporary directory); go test output to stdout.

set -eu

DOCKER=${DOCKER:-docker}
ENV_DIR=test/conformance/env
NODE="$DOCKER compose -f $ENV_DIR/compose.yaml -f $ENV_DIR/compose.handover.yaml"
GO="$DOCKER compose -f $ENV_DIR/compose.yaml -f $ENV_DIR/compose.go.yaml -f $ENV_DIR/compose.go-handover.yaml"
HANDOVER_DIR=${HANDOVER_DIR:-$(mktemp -d)}
WAIT="--wait --wait-timeout 180"

export IRRIGATION_TEST_URL=http://127.0.0.1:13000
export IRRIGATION_TEST_WS_URL=ws://127.0.0.1:13001
export IRRIGATION_TEST_DEVICESIM_URL=http://127.0.0.1:18080
export IRRIGATION_TEST_HANDOVER_DIR=$HANDOVER_DIR

phase() {
	echo "=== phase $1 ($2 backend)"
	IRRIGATION_TEST_HANDOVER=$1 IRRIGATION_TEST_BACKEND=$2 \
		go test -count=1 -v -run '^TestHandover$' ./test/conformance/
}

cleanup() {
	$NODE --profile tools down -v >/dev/null 2>&1 || true
}
on_exit() {
	status=$?
	if [ "$status" -ne 0 ]; then
		echo "=== logs (handover test failed)"
		$NODE logs --no-color 2>&1 || true
	fi
	cleanup
	exit "$status"
}
trap on_exit EXIT

if [ -z "${HANDOVER_NO_BUILD:-}" ]; then
	$NODE build
	$GO build backend
fi
cleanup

# Production layout as the Node backend has it: data/ and config/.
$NODE run --rm handover-tools \
	'cp /fixtures/irrigation.db /app/data/irrigation.db && cp /fixtures/config.json /app/config/config.json'
$NODE up -d $WAIT
phase node-before node

# Switch: stop Node, hand the files to user 10001 (once), start Go.
$NODE stop backend
$NODE run --rm handover-tools 'chown -R 10001:10001 /app/data /app/config'
$GO up -d $WAIT --force-recreate --no-deps backend
phase go go

# Fallback: stop Go, start the Node image on the same files.
$GO stop backend
$NODE up -d $WAIT --force-recreate --no-deps backend
phase node-after node

# Switch again.
$NODE stop backend
$NODE run --rm handover-tools 'chown -R 10001:10001 /app/data /app/config'
$GO up -d $WAIT --force-recreate --no-deps backend
phase go-again go

echo "handover test passed (state in $HANDOVER_DIR)"
