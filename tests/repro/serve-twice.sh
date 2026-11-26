#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
#
# A second serve beside a running bot writes nothing (ADR 0027, amendment of 2026-11-25, (f);
# P42), on a scratch root, from the repository root:
#
#   bin/broodforge scratch run -- bash tests/repro/serve-twice.sh
#
# BF names another binary than bin/broodforge, for a build kept out of bin/. One serve runs in
# the background until status answers ok; a second serve on the same root exits 1 with
# `error: start-control: another bot owns <address>`, and the listing of data/ and credentials/
# (every file with its size and time, every directory by name) is the same before and after it;
# then stop ends the first. The bot's output is serve.log under the root, which scratch run keeps
# on a failure. The window while a bot starts is covered by internal/cli's
# TestServeOrderWhileStarting, which can hold the start.
set -euo pipefail

bf=${BF:-bin/broodforge}
: "${BROODFORGE_ROOT:?run this under broodforge scratch run}"
root=${BROODFORGE_ROOT//\\//}
log=$root/serve.log

fail() {
	echo "serve-twice: $*" >&2
	exit 1
}

# listing: data/ and credentials/, files with size and modification time, directories by name
# (a directory's time is updated lazily on NTFS).
listing() {
	(cd "$root" && find data credentials \( -type d -printf '%p/\n' \) -o \( -type f -printf '%p %s %T@\n' \) | LC_ALL=C sort)
}

"$bf" serve >"$log" 2>&1 &
serve=$!
trap 'kill "$serve" 2>/dev/null || true' EXIT
"$bf" status --wait 10 --expect ok >/dev/null || fail "the bot did not answer (serve.log: $log)"

before=$(listing)
set +e
second=$("$bf" serve 2>&1)
code=$?
set -e
printf '%s\n' "$second"
[ "$code" -eq 1 ] || fail "the second serve exited $code, want 1"
grep -q '^error: start-control: another bot owns ' <<<"$second" || fail "the second serve did not refuse start-control"
after=$(listing)
if [ "$before" != "$after" ]; then
	diff <(printf '%s\n' "$before") <(printf '%s\n' "$after") >&2 || true
	fail "data/ or credentials/ changed under the second serve"
fi

"$bf" stop >/dev/null
wait "$serve" || fail "serve exited $? (serve.log: $log)"
trap - EXIT
set +e
status=$("$bf" status 2>&1)
code=$?
set -e
[ "$code" -eq 1 ] && grep -q '^error: not-running: ' <<<"$status" || fail "status after stop: exit $code $status"
echo "serve-twice: ok"
