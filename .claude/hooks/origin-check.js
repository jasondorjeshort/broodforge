#!/usr/bin/env node
// SPDX-License-Identifier: GPL-3.0-or-later
// SessionStart hook: tells a session that starts on a stale or diverged checkout to stop and tell
// the owner, before it works a day on code its origin has already moved past. Only the pusher
// fetches, so nothing else would notice that origin holds commits this checkout never saw.
//
// What it does, read-only: for the current branch's upstream (branch.<b>.remote and
// branch.<b>.merge), one `git ls-remote <remote> <merge ref>` under a short timeout, then local
// reads only (cat-file, merge-base --is-ancestor, rev-list --count, rev-parse). It never fetches
// (no lazy fetch from a partial clone's promisor either), never changes a ref or an object, never
// prompts (no terminal, askpass or GCM prompt; ssh in BatchMode unless the user names their own ssh
// command), and on timeout kills ls-remote's whole process tree.
//   - Origin's tip is already in HEAD's history and the recorded remote-tracking ref equals it, or
//     there is none: silent.
//   - Origin's tip is not in HEAD's history (its objects absent, or fetched but not integrated):
//     additionalContext saying the checkout is behind or diverged, with the sha, and that the session
//     does no work and tells the owner first; the pusher fetches. Beside it, a one-line
//     systemMessage shown to the owner directly (ownerLineFor).
//   - Origin's tip is in HEAD's history but the recorded ref differs (out of date, or origin moved
//     back): a one-line note, no instruction to stop and nothing shown to the owner, since nothing on
//     origin is missing here.
// Silent, exit 0: policy session.originCheck false, not a repository, detached HEAD, no upstream, an
// upstream that is a local branch, ls-remote failing (offline, no access, timeout), the upstream
// branch absent on the remote, and any error at all. A broken hook must never block a session.
//
// The directory checked is the payload's cwd, else CLAUDE_PROJECT_DIR, else the process's own.
// Registered in .claude/settings.json under SessionStart (matcher startup|resume|clear).
// Policy: session.originCheck (policy.js; default true).
//
// Debug: node .claude/hooks/origin-check.js --explain [dir]
//   prints the verdict as JSON ({ state, reason, ... }) and the context it would emit, for dir or the
//   current directory; reads no stdin. Harness: node .claude/hooks/test-hooks.js --only OC
'use strict';
const { spawn, spawnSync } = require('child_process');

const LS_REMOTE_MS = 8000; // under the 20 s timeout settings.json gives the hook
const LOCAL_MS = 5000;
// The ssh command for ls-remote when neither the environment (GIT_SSH_COMMAND, GIT_SSH) nor the
// repository's config (core.sshCommand) names one: no passphrase, password or host-key prompt. A
// user's own ssh command (plink, a wrapper) is left alone and may still prompt until the timeout,
// which then kills the whole process tree.
const BATCH_SSH = 'ssh -o BatchMode=yes -o ConnectTimeout=5';

// git's environment for every call: never ask anyone anything (a hook has no terminal, and a prompt
// would only wait for the timeout): no terminal prompt, no askpass program (an empty GIT_ASKPASS
// outranks core.askPass and SSH_ASKPASS), no GCM dialog; never fetch a missing object from a
// promisor (partial clone; git 2.45 and later honour GIT_NO_LAZY_FETCH); and no inherited
// repository variables that would point -C away. extra adds GIT_SSH_COMMAND for ls-remote.
function gitEnv(extra) {
  const env = Object.assign({}, process.env, {
    GIT_TERMINAL_PROMPT: '0', GCM_INTERACTIVE: 'never', GIT_ASKPASS: '', SSH_ASKPASS_REQUIRE: 'never', GIT_NO_LAZY_FETCH: '1',
  }, extra);
  for (const k of ['GIT_DIR', 'GIT_WORK_TREE', 'GIT_INDEX_FILE', 'GIT_OBJECT_DIRECTORY', 'GIT_COMMON_DIR']) delete env[k];
  return env;
}

// Runs git in dir. Returns { code, out }: code null when git could not run or timed out.
function git(dir, args, ms) {
  const r = spawnSync('git', ['-C', dir, ...args], {
    encoding: 'utf8', input: '', timeout: ms || LOCAL_MS, windowsHide: true, env: gitEnv(), maxBuffer: 4 * 1024 * 1024,
  });
  if (r.error || r.status === null) return { code: null, out: '' };
  return { code: r.status, out: (r.stdout || '').trim() };
}

// Kills child and everything it started: spawnSync's timeout kills git alone, and on Windows the ssh
// it started would outlive it. taskkill /T on Windows; elsewhere the child leads its own process
// group (spawned detached), which also leaves it without a controlling terminal to prompt on.
function killTree(child) {
  try {
    if (process.platform === 'win32') {
      spawnSync('taskkill', ['/PID', String(child.pid), '/T', '/F'], { stdio: 'ignore', windowsHide: true, timeout: 5000 });
    } else {
      process.kill(-child.pid, 'SIGKILL');
    }
  } catch (_) {
    try { child.kill('SIGKILL'); } catch (_e) { /* already gone */ }
  }
}

// git ls-remote, the one call that leaves the machine: asynchronous so that a timeout can kill the
// process tree. Resolves { code, out } as git() does; never rejects.
function lsRemote(dir, remote, merge, ms) {
  return new Promise((resolve) => {
    const env = process.env.GIT_SSH_COMMAND || process.env.GIT_SSH || value(dir, ['config', '--get', 'core.sshCommand']) !== null
      ? gitEnv() : gitEnv({ GIT_SSH_COMMAND: BATCH_SSH });
    let child;
    try {
      child = spawn('git', ['-C', dir, 'ls-remote', remote, merge], {
        env, windowsHide: true, stdio: ['ignore', 'pipe', 'ignore'], detached: process.platform !== 'win32',
      });
    } catch (_) { resolve({ code: null, out: '' }); return; }
    let out = '';
    let done = false;
    const finish = (code) => {
      if (done) return;
      done = true;
      clearTimeout(timer);
      resolve({ code, out: out.trim() });
    };
    const timer = setTimeout(() => {
      killTree(child);
      try { child.stdout.destroy(); child.unref(); } catch (_) { /* nothing left to release */ }
      finish(null);
    }, ms);
    child.stdout.setEncoding('utf8');
    child.stdout.on('data', (d) => { out += d; });
    child.on('error', () => finish(null));
    child.on('close', (code) => finish(code));
  });
}

// True when git may lazily fetch a missing object here: a partial clone (extensions.partialClone)
// under a git older than 2.45, which ignores GIT_NO_LAZY_FETCH.
function mayLazyFetch(dir) {
  if (value(dir, ['config', '--get', 'extensions.partialClone']) === null) return false;
  const m = /(\d+)\.(\d+)/.exec(value(dir, ['version']) || '');
  return !m || Number(m[1]) < 2 || (Number(m[1]) === 2 && Number(m[2]) < 45);
}
const value = (dir, args, ms) => { const r = git(dir, args, ms); return r.code === 0 && r.out !== '' ? r.out : null; };
// merge-base --is-ancestor: true (exit 0), false (exit 1), null (anything else).
function isAncestor(dir, a, b) {
  const r = git(dir, ['merge-base', '--is-ancestor', a, b]);
  return r.code === 0 ? true : r.code === 1 ? false : null;
}
const count = (dir, range) => { const v = value(dir, ['rev-list', '--count', range]); return v === null ? null : Number(v); };
const short = (sha) => sha.slice(0, 10);
// A count read from rev-list, or "some commits" when it could not be read.
const commits = (n) => (typeof n === 'number' && Number.isFinite(n) ? `${n} commit${n === 1 ? '' : 's'}` : 'some commits');

// The verdict for one directory. Resolves { state, reason?, ... }; state is one of skip, current,
// behind, diverged, missing (origin has commits HEAD lacks, relation unknown) or stale-ref.
async function check(dir, policy) {
  if (policy && policy.session && policy.session.originCheck === false) return { state: 'skip', reason: 'session.originCheck is false' };
  if (value(dir, ['rev-parse', '--is-inside-work-tree']) !== 'true') return { state: 'skip', reason: 'not a git work tree' };
  const branch = value(dir, ['symbolic-ref', '-q', '--short', 'HEAD']);
  if (branch === null) return { state: 'skip', reason: 'detached HEAD' };
  const remote = value(dir, ['config', '--get', `branch.${branch}.remote`]);
  const merge = value(dir, ['config', '--get', `branch.${branch}.merge`]);
  if (remote === null || merge === null) return { state: 'skip', reason: `branch ${branch} has no upstream` };
  if (remote === '.') return { state: 'skip', reason: `branch ${branch} tracks a local branch` };
  // The remote-tracking ref git records for the upstream (refs/remotes/<remote>/<b>), when it has one.
  const upstream = value(dir, ['rev-parse', '--symbolic-full-name', '@{upstream}']);
  const tracking = upstream && upstream.startsWith('refs/remotes/') ? value(dir, ['rev-parse', '--verify', '-q', upstream]) : null;
  const trackingName = upstream && upstream.startsWith('refs/remotes/') ? upstream.slice('refs/remotes/'.length) : `${remote}/${merge.replace(/^refs\/heads\//, '')}`;
  const ls = await lsRemote(dir, remote, merge, LS_REMOTE_MS);
  if (ls.code !== 0) return { state: 'skip', reason: `git ls-remote ${remote} ${merge} failed (offline, no access, or timed out)` };
  const line = ls.out.split('\n').map((l) => l.trim().split(/\s+/)).find((w) => w.length === 2 && w[1] === merge);
  if (!line || !/^[0-9a-f]{40,64}$/.test(line[0])) return { state: 'skip', reason: `${merge} is not on ${remote}` };
  const sha = line[0];
  const head = value(dir, ['rev-parse', '--verify', '-q', 'HEAD']);
  if (head === null) return { state: 'skip', reason: 'HEAD has no commit' };
  const base = { branch, remote, merge, trackingName, sha, head, tracking };
  // Origin's tip at the recorded ref or at HEAD is known to be here without asking for the object;
  // otherwise cat-file, except where it could fetch the object (an old git on a partial clone),
  // which counts as absent.
  const have = sha === tracking || sha === head || (!mayLazyFetch(dir) && git(dir, ['cat-file', '-e', `${sha}^{commit}`]).code === 0);
  if (have) {
    const inHead = isAncestor(dir, sha, head);
    if (inHead === null) return { state: 'skip', reason: 'merge-base failed' };
    if (inHead) {
      // No recorded ref is not a stale one: nothing to say.
      if (tracking === sha || tracking === null) return Object.assign(base, { state: 'current' });
      const movedBack = tracking !== null && isAncestor(dir, sha, tracking) === true;
      return Object.assign(base, { state: 'stale-ref', movedBack });
    }
    const behindBy = count(dir, `${head}..${sha}`);
    const aheadBy = count(dir, `${sha}..${head}`);
    return Object.assign(base, { state: aheadBy ? 'diverged' : 'behind', behindBy, aheadBy, objects: true });
  }
  // Origin's tip is not here at all. The recorded ref tells whether HEAD has work of its own.
  if (tracking === null) return Object.assign(base, { state: 'missing', objects: false });
  const aheadBy = count(dir, `${tracking}..${head}`);
  return Object.assign(base, { state: aheadBy ? 'diverged' : 'behind', behindBy: null, aheadBy, objects: false });
}

// The additionalContext for a verdict, or null for silence.
function contextFor(v) {
  if (!['stale-ref', 'behind', 'diverged', 'missing'].includes(v.state)) return null;
  const where = `${v.remote}'s ${v.merge.replace(/^refs\/heads\//, '')}`;
  const head = `HEAD (${short(v.head)}, branch ${v.branch})`;
  const recorded = v.tracking ? `the recorded ${v.trackingName} (${short(v.tracking)})` : `no recorded ${v.trackingName}`;
  const lead = 'Origin check (SessionStart hook; read-only git ls-remote, nothing fetched):';
  const stop = `Do no work in this checkout: tell the owner this first and wait for their answer. Do not fetch, pull, merge or rebase to fix it; the pusher fetches (.claude/agents/pusher.md), and the owner may rather work in the checkout that has these commits.`;
  if (v.state === 'stale-ref') {
    return v.movedBack
      ? `${lead} ${where} is at ${short(v.sha)}, behind ${recorded}: origin moved back (a rewound or force-pushed branch). ${head} already contains origin's tip, so nothing on origin is missing here; tell the owner origin was rewound.`
      : `${lead} ${where} is at ${short(v.sha)}, already in ${head}'s history, but ${recorded} is out of date. Nothing on origin is missing here; no action needed.`;
  }
  let what;
  if (v.state === 'behind') {
    what = v.objects
      ? `this checkout is BEHIND origin. ${where} is at ${short(v.sha)}; ${head} lacks ${commits(v.behindBy)} of it (fetched here but not integrated).`
      : `this checkout is BEHIND origin. ${where} is at ${short(v.sha)}, a commit this checkout does not have: origin has commits pushed from elsewhere since ${recorded} was last fetched. ${head} has no commits of its own beyond that ref.`;
  } else if (v.state === 'diverged') {
    what = v.objects
      ? `this checkout has DIVERGED from origin. ${where} is at ${short(v.sha)}; ${head} lacks ${commits(v.behindBy)} of it and has ${commits(v.aheadBy)} origin does not.`
      : `this checkout has DIVERGED from origin. ${where} is at ${short(v.sha)}, a commit this checkout does not have (pushed from elsewhere since ${recorded} was last fetched), and ${head} has ${commits(v.aheadBy)} that ref does not.`;
  } else {
    what = `origin has commits this checkout lacks. ${where} is at ${short(v.sha)}, a commit this checkout does not have, and with ${recorded} whether ${head} is behind or diverged cannot be told without a fetch.`;
  }
  return `${lead} ${what} ${stop}`;
}

// The one line shown to the owner (SessionStart systemMessage) when the session is told to stop:
// behind, diverged, or missing (relation unknown, written "behind or diverged"). The note-only
// stale-ref case and silence show the owner nothing. Wording shown to the owner 2026-11-25; the
// label is this project's name.
const OWNER_LABEL = 'Broodforge';
function ownerLineFor(v) {
  const how = { behind: 'behind', diverged: 'diverged', missing: 'behind or diverged' }[v.state];
  if (!how) return null;
  return `${OWNER_LABEL}: ${v.remote}/${v.merge.replace(/^refs\/heads\//, '')} has commits this checkout lacks (${how}, origin at ${short(v.sha)}). The session will wait for you before doing any work.`;
}

function emit(text, ownerLine) {
  const out = { hookSpecificOutput: { hookEventName: 'SessionStart', additionalContext: text } };
  if (ownerLine) out.systemMessage = ownerLine;
  process.stdout.write(JSON.stringify(out));
}

function loadPolicy() {
  try { return require('./policy').load().policy; } catch (_) { return null; }
}

async function main() {
  const argv = process.argv.slice(2);
  if (argv[0] === '--explain') {
    const dir = argv[1] || process.cwd();
    const v = await check(dir, loadPolicy());
    process.stdout.write(`${JSON.stringify(Object.assign({ dir }, v), null, 2)}\ncontext: ${contextFor(v) || '(none; silent)'}\n` +
      `owner: ${ownerLineFor(v) || '(none)'}\n`);
    return;
  }
  let payload = {};
  try { payload = JSON.parse(require('fs').readFileSync(0, 'utf8')) || {}; } catch (_) { payload = {}; }
  const str = (s) => (typeof s === 'string' && s !== '' ? s : null);
  const dir = str(payload.cwd) || str(process.env.CLAUDE_PROJECT_DIR) || process.cwd();
  const v = await check(dir, loadPolicy());
  const text = contextFor(v);
  if (text) emit(text, ownerLineFor(v));
}

module.exports = { check, contextFor, ownerLineFor };

if (require.main === module) {
  process.exitCode = 0;
  // Fail open: an error, thrown or rejected, prints nothing and exits 0.
  try { main().catch(() => { process.exitCode = 0; }); } catch (_) { /* no output */ }
}
