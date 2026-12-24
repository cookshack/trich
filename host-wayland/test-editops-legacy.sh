#!/bin/sh
# Independent runner case for test-editops.sh (legacy mode; todo 089 split).
# weight: 10000 (runner scheduling hint)
set -eu
DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
exec env TRICH_EDITOPS_MODE=legacy "$DIR/test-editops.sh"
