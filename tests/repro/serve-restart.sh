#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
#
# The boot start's loop, `serve --restart` (decisions/0027-setup-boot.md, the loop; P49), on a
# scratch root, from the repository root:
#
#   bin/broodforge scratch run -- bash tests/repro/serve-restart.sh
#
# BF names another binary than bin/broodforge. `serve --restart --restart-delay 1 --discord
# dry-run` runs in the background until status answers ok; a second loop beside it exits 0 with
# `a bot already answers; left alone` in data/boot.log and starts nothing; `stop` ends the bot,
# its loop exits 0, and `clean stop` is the last line of data/boot.log. The loop's output is
# loop.log under the root, the bot's data/serve.out.log, which scratch run keeps on a failure.
set -euo pipefail

bf=${BF:-bin/broodforge}
: "${BROODFORGE_ROOT:?run this under broodforge scratch run}"
root=${BROODFORGE_ROOT//\\//}
log=$root/loop.log
boot=$root/data/boot.log

fail() {
	echo "serve-restart: $*" >&2
	[ -f "$boot" ] && sed 's/^/  boot.log  /' "$boot" >&2
	exit 1
}

"$bf" serve --restart --restart-delay 1 --discord dry-run >"$log" 2>&1 &
loop=$!
trap 'kill "$loop" 2>/dev/null || true' EXIT
"$bf" status --wait 10 --expect ok >/dev/null || fail "the bot did not answer (loop.log: $log)"
grep -q '  loop started  ' "$boot" || fail "no loop started line"
grep -q '  started  pid [0-9]*$' "$boot" || fail "no started line"

# A second loop beside the running bot leaves it alone and exits 0.
set +e
"$bf" serve --restart --restart-delay 1 --discord dry-run >"$root/loop2.log" 2>&1
code=$?
set -e
[ "$code" -eq 0 ] || fail "the second loop exited $code, want 0 ($(cat "$root/loop2.log"))"
[ "$(grep -c '  a bot already answers; left alone$' "$boot")" -eq 1 ] || fail "the second loop did not leave the bot alone"
[ "$(grep -c '  started  pid ' "$boot")" -eq 1 ] || fail "the second loop started a bot"

"$bf" stop >/dev/null
wait "$loop" || fail "the loop exited $? (loop.log: $log)"
trap - EXIT
last=$(tail -n 1 "$boot")
[ "${last#*  }" = "clean stop" ] || fail "the last line of boot.log is $last"
grep -q '  exited  0  after [0-9]* s$' "$boot" || fail "no exited 0 line"
set +e
status=$("$bf" status 2>&1)
code=$?
set -e
[ "$code" -eq 1 ] && grep -q '^error: not-running: ' <<<"$status" || fail "status after stop: exit $code $status"
sed 's/^/boot.log  /' "$boot"
echo "serve-restart: ok"
