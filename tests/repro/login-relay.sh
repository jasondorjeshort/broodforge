#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
#
# The direct-message login relay, off by default and switched on by hand (P51;
# 05-debug-interface-credentials.md, The login relay, Reproduce), on a scratch root, from the
# repository root:
#
#   bin/broodforge scratch run -- bash tests/repro/login-relay.sh
#
# BF names another binary than bin/broodforge. The engine is the login stand-in
# (internal/tools/loginstandin), built into the scratch root and written as engine.path, so
# nothing is signed in anywhere; relay.loginByDirectMessage is set true in the scratch root's own
# config/instance.json, and `serve --discord dry-run` says so on stderr in its two warnings. User
# 1001 is registered and three subscriptions added:
#   - good-code through the three inject lines (command, click, modal): the first usable, the
#     direct message's posts relay-link, relay-checking, relay-done;
#   - the distinctive bad code on the second: relay-failed, still needs-login, audit reason exit;
#   - a login of the third started, the key set false and `config reload`: reloaded  relay, the
#     login failed relay-off, its post relay-off; then the command again answers the host route,
#     with no new outbox line and no new audit row.
# Every command's output is kept in transcript.txt under the root. The link reaches nothing but
# the dry run's direct message, which the outbox records by name, and no code is shown: a hit for
# the link's host, a code or the engine's words in the transcript, serve.log, the audit rows or
# the outbox's --json fails the run. scratch run keeps the root on a failure.
set -euo pipefail

bf=${BF:-bin/broodforge}
: "${BROODFORGE_ROOT:?run this under broodforge scratch run}"
root=${BROODFORGE_ROOT//\\//}
log=$root/serve.log
transcript=$root/transcript.txt
bad=zz-distinct-bad-code-zz
: >"$transcript"

fail() {
	echo "login-relay: $*" >&2
	exit 1
}

# run prints a command and its output, and keeps both in the transcript.
run() {
	echo "\$ $*" | tee -a "$transcript"
	"$@" 2>&1 | tee -a "$transcript"
	return "${PIPESTATUS[0]}"
}

# The stand-in as engine.path, and the key on by hand.
go build -o "$root/standin/" ./internal/tools/loginstandin
engine=$(ls "$root"/standin/loginstandin*)
inst=$root/config/instance.json
grep -q '"path": ""' "$inst" || fail "the scratch config has no empty engine.path to set"
grep -q '"loginByDirectMessage": false' "$inst" || fail "the scratch config has no relay key set false"
sed -i "s|\"path\": \"\"|\"path\": \"$engine\"|; s|\"loginByDirectMessage\": false|\"loginByDirectMessage\": true|" "$inst"
run "$bf" config check | grep -q 'relay.loginByDirectMessage is on: members sign in through Discord' ||
	fail "config check does not warn of the terms"

"$bf" serve --discord dry-run >"$log" 2>&1 &
serve=$!
trap 'kill "$serve" 2>/dev/null || true' EXIT
"$bf" status --wait 10 --expect ok >/dev/null || fail "the bot did not answer (serve.log: $log)"
grep -q 'relay.loginByDirectMessage is on: members' "$log" || fail "serve did not warn of the terms"
grep -q 'relay.loginByDirectMessage is on with spawn.backend same-account' "$log" || fail "serve did not warn of the gap"
run "$bf" status | grep -q '^relay: login by direct message$' || fail "status has no relay line"

run "$bf" register 1001 --name "Ada Example" --email ada@example.com >/dev/null
subs=()
for label in first second third; do
	subs+=("$("$bf" credential add --kind subscription --user 1001 --label "$label" </dev/null)")
done
echo "added ${subs[*]}" | tee -a "$transcript"

# login starts the relay's login of id and prints the button's custom id, read from the outbox.
login() {
	local id=$1
	run "$bf" discord inject command --channel 100 --user 1001 --roles 10 "/credential login id:$id" |
		grep -qx 'ephemeral  Check your direct messages from Broodforge\.' || fail "/credential login $id did not answer check your DMs"
	"$bf" session outbox - --channel dm:1001 --json | grep -o "\"customId\":\"bfl:$id:[0-9a-f]*\"" | tail -1 |
		sed 's/"customId":"//; s/"$//'
}

# submit clicks the button, checks the form's id, and submits the code read from stdin.
submit() {
	local button=$1
	local form=bfm:login-code:${button#bfl:}
	run "$bf" discord inject click --custom-id "$button" --user 1001 | grep -qx "modal  $form" ||
		fail "the button did not open the form $form"
	run "$bf" discord inject modal --custom-id "$form" --user 1001 | grep -qx 'none  login finishing' ||
		fail "the form was not taken"
}

# outcome waits for the credential's login to end and prints its status.
outcome() {
	local id=$1
	for _ in $(seq 1 40); do
		if "$bf" credential show "$id" --json | grep -q '"login":null'; then
			"$bf" credential show "$id" --json | grep -o '"status":"[a-z-]*"'
			return 0
		fi
		sleep 0.25
	done
	fail "the login of $id did not end"
}

# 1. good-code: usable, the three posts.
button=$(login "${subs[0]}")
[ -n "$button" ] || fail "no button in the outbox for ${subs[0]}"
run "$bf" credential show "${subs[0]}" --json | grep -q '"login":{"state":"waiting-code","user":"1001"' || fail "no login in flight"
printf 'good-code\n' | submit "$button"
[ "$(outcome "${subs[0]}")" = '"status":"usable"' ] || fail "${subs[0]} is not usable"
names=$("$bf" session outbox - --channel dm:1001 | tee -a "$transcript" | awk '{print $3 " " $NF}' | paste -sd, -)
[ "$names" = "create relay-link,edit relay-checking,edit relay-done" ] || fail "the posts after good-code: $names"

# 2. the distinctive bad code: relay-failed, still needs-login, reason exit.
button=$(login "${subs[1]}")
printf '%s\n' "$bad" | submit "$button"
[ "$(outcome "${subs[1]}")" = '"status":"needs-login"' ] || fail "${subs[1]} changed status after the bad code"
run "$bf" session outbox - --channel dm:1001 | tail -1 | grep -q '  edit  .*  relay-failed$' || fail "the bad code's post is not relay-failed"
run "$bf" audit --kind credential-login --json | grep -q "\"details\":{\"id\":\"${subs[1]}\",\"route\":\"relay\",\"reason\":\"exit\"}" ||
	fail "no failed row with reason exit"

# 3. a login in flight, the key switched off: relay-off; then the host route.
login "${subs[2]}" >/dev/null
sed -i 's|"loginByDirectMessage": true|"loginByDirectMessage": false|' "$inst"
run "$bf" config reload | grep -qx 'reloaded  relay' || fail "the reload did not say reloaded  relay"
[ "$(outcome "${subs[2]}")" = '"status":"needs-login"' ] || fail "${subs[2]} changed status at relay-off"
run "$bf" audit --kind credential-login --json | grep -q "\"details\":{\"id\":\"${subs[2]}\",\"route\":\"relay\",\"reason\":\"relay-off\"}" ||
	fail "no failed row with reason relay-off"
run "$bf" session outbox - --channel dm:1001 | tail -1 | grep -q '  edit  .*  relay-off$' || fail "the switched-off post is not relay-off"
posts=$("$bf" session outbox - --channel dm:1001 | wc -l)
rows=$("$bf" audit --kind credential-login --json | wc -l)
run "$bf" discord inject command --channel 100 --user 1001 --roles 10 "/credential login id:${subs[2]}" |
	grep -qx "ephemeral  The owner signs ${subs[2]} in on the host and sends you a link; reply with the code\\." ||
	fail "with the key off, /credential login did not answer the host route"
[ "$("$bf" session outbox - --channel dm:1001 | wc -l)" -eq "$posts" ] || fail "the key off posted a direct message"
[ "$("$bf" audit --kind credential-login --json | wc -l)" -eq "$rows" ] || fail "the key off wrote a credential-login row"
run "$bf" status | grep -q '^relay:' && fail "status still has the relay line"

run "$bf" session outbox - --channel dm:1001 --json >/dev/null
run "$bf" audit --json >/dev/null
"$bf" stop >/dev/null
wait "$serve" || fail "serve exited $? (serve.log: $log)"
trap - EXIT

# Neither the link, a code nor the engine's words anywhere.
leaks=$(cat "$transcript" "$log" | grep -n "example\.invalid\|code_challenge\|good-code\|$bad\|Invalid code" || true)
[ -z "$leaks" ] || fail "the link, a code or the engine's words showed: $leaks"
echo "login-relay: ok"
