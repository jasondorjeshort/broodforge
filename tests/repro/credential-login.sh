#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
#
# credential login <id> runs the engine's own sign-in in the caller's terminal and the bot
# records the credential usable (P50; 05-debug-interface-credentials.md, The host sign-in), on a
# scratch root, from the repository root:
#
#   bin/broodforge scratch run -- bash tests/repro/credential-login.sh
#
# BF names another binary than bin/broodforge. The engine is the login stand-in
# (internal/tools/loginstandin), built into the scratch root and written as engine.path, so
# nothing is signed in anywhere. The bot serves `serve --discord dry-run`; user 1001 is
# registered and two subscriptions added; `printf 'good-code\n' | broodforge credential login`
# makes the first usable (credential show --json, credential list, one credential-login audit
# row), `bad-code` fails the second with login-failed and leaves it needs-login, and --print gives
# the sh and PowerShell forms. Every command's output is kept in transcript.txt under the root;
# the stand-in's own `Open https://example.invalid/...` line is the one place its link may show,
# and the code never shows: a hit for either anywhere else (the transcript, the audit rows, the
# bot's serve.log) fails the run. scratch run keeps the root on a failure.
set -euo pipefail

bf=${BF:-bin/broodforge}
: "${BROODFORGE_ROOT:?run this under broodforge scratch run}"
root=${BROODFORGE_ROOT//\\//}
log=$root/serve.log
transcript=$root/transcript.txt
: >"$transcript"

fail() {
	echo "credential-login: $*" >&2
	exit 1
}

# run prints a command and its output, and keeps both in the transcript.
run() {
	echo "\$ $*" | tee -a "$transcript"
	"$@" 2>&1 | tee -a "$transcript"
	return "${PIPESTATUS[0]}"
}

# The stand-in, as engine.path.
go build -o "$root/standin/" ./internal/tools/loginstandin
engine=$(ls "$root"/standin/loginstandin*)
grep -q '"path": ""' "$root/config/instance.json" || fail "the scratch config has no empty engine.path to set"
sed -i "s|\"path\": \"\"|\"path\": \"$engine\"|" "$root/config/instance.json"
run "$bf" config check >/dev/null || fail "config check failed with the stand-in as engine.path"

"$bf" serve --discord dry-run >"$log" 2>&1 &
serve=$!
trap 'kill "$serve" 2>/dev/null || true' EXIT
"$bf" status --wait 10 --expect ok >/dev/null || fail "the bot did not answer (serve.log: $log)"

run "$bf" register 1001 --name "Ada Example" --email ada@example.com >/dev/null
sub=$("$bf" credential add --kind subscription --user 1001 --label owner </dev/null)
sub2=$("$bf" credential add --kind subscription --user 1001 --label second </dev/null)
echo "added $sub and $sub2" | tee -a "$transcript"

# The sign-in: the stand-in prints its link on the terminal and reads the code from stdin.
echo "\$ $bf credential login $sub    (the good code on stdin)" | tee -a "$transcript"
set +e
printf 'good-code\n' | "$bf" credential login "$sub" 2>&1 | tee -a "$transcript"
code=${PIPESTATUS[1]}
set -e
[ "$code" -eq 0 ] || fail "credential login $sub exited $code"
run "$bf" credential show "$sub" --json | grep -q '"status":"usable"' || fail "$sub is not usable"
run "$bf" credential list | grep -q "^$sub  subscription  1001  owner  usable  " || fail "credential list does not show $sub usable"
rows=$(run "$bf" audit --kind credential-login --json | grep -c '"kind":"credential-login"') || true
[ "$rows" -eq 1 ] || fail "want one credential-login audit row, got $rows"
"$bf" audit --kind credential-login --json | grep -q "\"details\":{\"id\":\"$sub\",\"route\":\"host\"}" || fail "the audit row's details"

# A wrong code: login-failed, exit 1, the status unchanged.
echo "\$ $bf credential login $sub2    (a wrong code on stdin)" | tee -a "$transcript"
set +e
printf 'bad-code\n' | "$bf" credential login "$sub2" >"$root/bad.out" 2>&1
code=$?
set -e
cat "$root/bad.out" | tee -a "$transcript"
[ "$code" -eq 1 ] || fail "bad-code exited $code, want 1"
grep -q "^error: login-failed: the engine's sign-in exited 1; $sub2 is still needs-login$" "$root/bad.out" || fail "bad-code did not refuse login-failed"
run "$bf" credential show "$sub2" | grep -q "  needs-login  " || fail "$sub2 changed status after bad-code"

# --print: both forms, nothing run.
printed=$(run "$bf" credential login "$sub" --print)
grep -q '^sh  CLAUDE_CONFIG_DIR=' <<<"$printed" || fail "--print has no sh form"
grep -q "^powershell  \$env:CLAUDE_CONFIG_DIR = '" <<<"$printed" || fail "--print has no PowerShell form"
grep -q "Remove-Item Env:CLAUDE_CONFIG_DIR$" <<<"$printed" || fail "the PowerShell form does not remove the variable"

"$bf" stop >/dev/null
wait "$serve" || fail "serve exited $? (serve.log: $log)"
trap - EXIT

# Neither the link nor the code anywhere but the stand-in's own line on the terminal.
leaks=$(cat "$transcript" "$log" | grep -n 'example\.invalid\|good-code' |
	grep -v '^[0-9]*:Open https://example\.invalid/authorize?code_challenge=[A-Za-z]*&state=[A-Za-z]*$' || true)
[ -z "$leaks" ] || fail "the link or the code showed outside the stand-in's line: $leaks"
"$bf" audit --json | grep -q 'example\.invalid\|good-code' && fail "an audit row holds the link or the code"
echo "credential-login: ok"
