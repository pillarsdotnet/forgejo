<!--
Copyright (c) 2026 Robert August Vincent II <pillarsdotnet@gmail.com>
Co-author: Claude Code.
-->

# `Forgejo`, patched for a post-quantum SSH key and a quiet runner

This repository builds the `Forgejo` that `forgejo.bobbalisa.org` runs: the
current upstream release, plus two patches. The first accepts the estate key
`id_pillarsdotnet`, which is an `ssh-mldsa44-ed25519` key — the hybrid
ML-DSA-44 and Ed25519 composite algorithm that OpenSSH 10.6 generates; a
release `Forgejo` rejects such a key and no `app.ini` setting admits it. The
second holds a runner's task request open until there is a job for it,
instead of answering "nothing to do" at once. The result is a Debian package
in the
[package registry](https://forgejo.bobbalisa.org/pillarsdotnet/-/packages),
built by `.forgejo/workflows/registry.yml` on every push that changes
`debian/changelog`.

`debian/rules` downloads the source release that `debian/upstream-tarball`
names and checks its `sha256`, applies the patches in `patches/forgejo`,
replaces the vendored `golang.org/x/crypto` with the `Gerrit` change that
`debian/upstream-crypto-cl` pins, builds with a `GOTOOLCHAIN` pinned to Go
1.27, proves the result accepts such a key, and installs it as
`/usr/bin/forgejo`.

**Installing the package does not deploy it.** `roles/forgejo` in
`bobbalisa_public` installs it and asserts the installed binary
still reports an `mldsa` build string, but the running service keeps serving
the binary it already started until it is restarted deliberately. That is
not an oversight: the host that builds this package is the host that serves
the forge, so a job here can publish the next version and must not deploy
it. Operating notes are in `.forgejo/OPERATING.md`, which is not mirrored.

## What the key patch is, and why configuration cannot replace it

Two lines, in `patches/forgejo/0001`:

- `models/asymkey/ssh_key_parse.go` gets a `case ssh.KeyAlgoMLDSA44Ed25519`
  returning `"mldsa44-ed25519", 256`.
- `modules/setting/ssh.go` gets `"mldsa44-ed25519": 256` in the default
  `MinimumKeySizes`.

Both are needed, and neither can be a setting. The key parses fine; what
fails is the type switch that works out its length, which errors with
`unsupported key length detection for type` **before** anything reads
`MinimumKeySizes`. So an `[ssh.minimum_key_sizes]` entry in `app.ini` is
never reached. The only configuration-only route is
`MINIMUM_KEY_SIZE_CHECK = false`, which also drops the RSA-3071 floor and
the DSA rejection for every key on the instance. Two lines keep the default
policy and add one algorithm to it.

Only the composite algorithm is added. `x/crypto` also implements the pure
ML-DSA types from `draft-sfluhrer-ssh-mldsa`, which that switch rejects as
well; no key here uses them, OpenSSH does not implement them, and they are
left alone on purpose.

## What the long-poll patch is, and what it costs

Nothing in `Forgejo` pushes a job to a runner: every job starts because a
runner asked for one. So the runner's `fetch_interval` is both the latency of
starting a job and the whole cost of an idle runner — 8640 requests a day at
the 10s interval this estate sets, every one of them answered with a 200
saying there is no work.

`patches/forgejo/0002` holds the request instead. With `[actions]`
`FETCH_TASK_WAIT_TIMEOUT` set, `FetchTask` subscribes to the tasks-version
scopes the runner polls on and waits, rather than answering at once. The
signal already existed: `IncreaseTaskVersion` is called wherever a job
becomes runnable and writes exactly the global, owner and repository rows a
runner reads, so the patch adds a waiter registry beside that counter and
publishes to it once the transaction commits. Assignment is untouched, which
is what makes the notification safe to lose: a job is still claimed by the
optimistic `UPDATE ... WHERE task_id = 0` that was always there, and a wait
nobody wakes expires and answers exactly as `Forgejo` does without it.

It is a held HTTP request on the `Connect` RPC that is already there, so no
protocol change, nothing in `actions-proto` to move, and nothing for a runner
to implement. **It is off unless configured**: the default is zero, so
installing the package changes no behaviour until `app.ini` says otherwise.

Two numbers bound the value. It must be shorter than the runner's
`fetch_timeout`, or the runner abandons a request the forge is still holding,
and shorter than the read timeout of whatever proxies the forge — `nginx`
defaults `proxy_read_timeout` to 60s. Against the 30s `fetch_timeout` this
estate sets, 25s leaves margin for both.

## Measuring whether the hold is working

Ask the forge for a task with the runner's own credentials and time the
answer. A forge holding the request answers after `FETCH_TASK_WAIT_TIMEOUT`
with no task in the body; a forge without the patch answers in milliseconds:

```sh
u=$(sudo python3 -c 'import json;print(json.load(open("/var/lib/forgejo-runner/.runner"))["uuid"])')
t=$(sudo python3 -c 'import json;print(json.load(open("/var/lib/forgejo-runner/.runner"))["token"])')
curl -sS -o /dev/null -w '%{time_total}s %{http_code}\n' --max-time 40 \
  -H 'Content-Type: application/json' -H "x-runner-uuid: $u" -H "x-runner-token: $t" \
  --data '{"tasksVersion":"0"}' \
  https://forgejo.bobbalisa.org/api/actions/runner.v1.RunnerService/FetchTask
```

**Run it only when no job is waiting.** It authenticates as the runner, so a
task that is available will be handed to `curl` and claimed by a client that
will never execute it, leaving the job stranded until the zombie-task
timeout. Measured on `racknerd` 2026-12-05, with the queue empty: 25.11s
and 25.16s against a 25s setting.

What the hold is worth is a latency question, and the forge's own database
answers it. A job with no upstream dependency that waited under a minute was
not queued behind other work, so its wait is the poll interval:

```sql
SELECT count(*) AS jobs,
       printf('%.2f', avg(j.started - j.created)) AS avg_s,
       printf('%.1f%%', 100.0*sum((j.started - j.created) <= 1)/count(*)) AS within_1s
FROM action_run_job j
WHERE j.started > 0
  AND (j.needs IS NULL OR j.needs IN ('', '[]', 'null'))
  AND (j.started - j.created) < 60
  AND j.created > strftime('%s','now','-7 days');
```

Before the patch went live: 7.08s and 61.1% over fourteen days at the 2s
interval, 11.17s and 25.0% in the hours after the interval went to 10s. The
cutoff is the assumption in that query, and it is stated rather than hidden -
`forgejo_runner_capacity` is 1 on this host, so 704 of the preceding 1457
jobs waited a minute or more purely for the runner to be free, and no change
to how a job is dispatched touches those.

Upstream has wanted this since 2024 and does not have it. The tracking issue
is [forgejo#3998](https://codeberg.org/forgejo/forgejo/issues/3998); the one
attempt at it,
[forgejo!3217](https://codeberg.org/forgejo/forgejo/pulls/3217), was closed
unmerged in June 2024 with its branch deleted, leaving three questions open
— shutdown, a hard iteration limit, and channel lifetime. The patch answers
all three, and is written to be sent upstream rather than kept local:
default off, no protocol change, tests included.

## The `x/crypto` change is not merged

`ssh-mldsa44-ed25519` does not exist in any released `golang.org/x/crypto`.
It is `Gerrit` CL 848605, tracked by
[golang/go#82315](https://github.com/golang/go/issues/82315), which entered
its final comment period on 2026-12-02 with a _likely accept_ from the
proposal review group. So this pin is temporary, and the patch above is
what survives it: once the algorithm ships in a release, drop the
replacement from `debian/rules` and let the vendored `x/crypto` supply it.

The whole `x/crypto` tree is substituted rather than the change
cherry-picked into the vendored copy. Six of the change's hunks do not apply
to the `x/crypto` 0.58.0 that `Forgejo` 17.0.2 vendors, because it is
written against `master`, which has moved on. Taking the whole tree also
drops `golang.org/x/crypto/openpgp`, which `GO-2026-5932` calls unmaintained
and unsafe by design and which 0.58.0 still ships — so the substitution
clears an advisory rather than adding one.

A `Gerrit` `patchset` ref is immutable, so `refs/changes/05/848605/3` is a
reproducible pin even though the change is still moving: a new `patchset` gets
a new ref and leaves that one alone. `debian/rules` asserts the commit after
fetching, so a ref that somehow changed fails the build instead of quietly
building something else. No copy of the diff is kept here — `Gerrit` owns it,
and a stale local copy of a moving change is worse than none.

**`Patchset` 2 carried a regression and `patchset` 3 does not.** `Patchset` 2,
which the earlier hand-built binary was built from, failed
`ssh/test.TestClientAuthDisconnect` 3/3 where `master` passed 3/3. Measured
again on 2026-12-02 against `patchset` 3: `./ssh/`, `./ssh/agent/` and
`./ssh/test/` all pass, `TestClientAuthDisconnect` passes 3/3 against both
OpenSSH 10.5p1 and 10.6p2, and the eight new composite tests pass.

## The build refuses to ship a binary that lost the patch

A `Forgejo` built without the patch starts, serves the web interface and the
registry, answers git over HTTPS and looks healthy. The only symptom is that
the post-quantum key stops working, which nothing notices until somebody
tries to use it. That is the failure mode this repository exists to make
impossible, so `debian/rules` asserts four things and fails the build on any
of them:

| assertion                                   | what it catches                                 |
| ------------------------------------------- | ----------------------------------------------- |
| `sha256` of the source tarball              | a substituted or truncated download             |
| `git rev-parse HEAD` of the CL checkout     | a `Gerrit` ref that is not what it was          |
| the binary reports `FORGEJO_VERSION`        | a stale binary left from an earlier build       |
| `debian/mldsa-check` parses a generated key | the patch, the substitution, or Go 1.27 missing |

`debian/mldsa-check/main.go` is the one that matters. It generates an
`ssh-mldsa44-ed25519` key, feeds it to `Forgejo`'s own
`SSHNativeParsePublicKey`, and checks both that the type comes back as
`mldsa44-ed25519` and that the default `MinimumKeySizes` admits it. It
generates a key rather than carrying one, because what is under test is the
algorithm and not anybody's particular key.

Go 1.27 is a hard requirement, not a preference: `x/crypto`'s ML-DSA code
sits behind a `go1.27` build constraint, and under an older toolchain the
composite algorithm compiles to an _unsupported_ stub. Of the three target
series only `stonking` packages a Go 1.27, so `debian/rules` pins the
toolchain through `GOTOOLCHAIN` and lets the series' own `go` download and
verify it.

## One package for three series

One `amd64` package installs on `noble`, `resolute` and `stonking` alike and
the same file goes to all three distributions in the registry, because the
build happens on `noble` and glibc is backward compatible. `dh_shlibdeps`
works out the floor and writes it into the package's dependencies — measured
at `libc6 (>= 2.34)`, which every target series clears with room to spare —
so apt enforces the claim rather than this paragraph. Built on `stonking`
instead, the same source would produce a package that will not run on
`noble`. `.forgejo/registry-upload` therefore carries no series matrix and no
series suffix on the version.

Upstream's `static-executable` target would make the series question moot
and is still not used. The static link alone needs 1.5 GB resident, against
a build that already peaks within 2% of the 2 GB its container is given;
`libc6 (>= 2.34)` buys the same portability for nothing.

The source release is used rather than a clone of the tag because it ships
the frontend already built, so no node toolchain is involved. A clone would
need `make frontend`, which means `npm install` on every build.

## Build it on real disk

**Do not build this from a tmpfs.** A Go module cache on `tmpfs` is `shmem`
that the kernel cannot reclaim and can only swap, where the same cache on a
real filesystem is ordinary page cache the kernel reclaims under pressure.
The difference is not marginal: in a container limited to 2 GB, the identical
recipe that peaks at 2.06 GB with 7 MB of swap on `ext4` exhausts both the
limit and all 2 GB of swap it is allowed, and is OOM-killed, when the work
tree sits on `/tmp`. Measure memory on real disk or do not measure it.

`go mod tidy` is in `debian/rules` for the same reason it looks like it
should not be. It is cheap — 3.6 s at 55 MB peak RSS, measured — and what
is expensive is the module downloading that happens with or without it. It
is also not optional: `go get` alone leaves a `go.sum` that builds the
binary but not the test files, and `go generate ./...` loads those, so
`generate-backend` fails _after_ writing all four `bindata` files. That
reads like a `bindata` problem and is not one.

`-p=2` in `GOFLAGS` leaves CPU for other work on the build host. It is not a
memory setting: the peak is cache rather than compiler heap, and `-p` barely
moves it.

The CI job's own margin, and the host it runs on, are in
`.forgejo/OPERATING.md`.

## The version carries an epoch

`1:17.0.2+mldsa1-1~ppa1`. The epoch is there because the host that runs this
`Forgejo` also has a third-party apt source enabled that publishes its own
`forgejo` package. Without an epoch, the day that source ships a `Forgejo`
newer than this one, apt takes it as an ordinary upgrade, the patch goes
away, and the symptom is the silent one above. An epoch means no `forgejo`
package without an epoch, from anywhere, can present itself as an upgrade.

The `+mldsa2` is this packaging's own revision of the patch set against an
unchanged upstream. Bump it when the patch set changes but `Forgejo` has not,
which is what adding the long-poll patch did.

## Taking a new upstream release

Three files, then a build:

```sh
v=17.0.3   # the new upstream release
curl -fsS "https://codeberg.org/forgejo/forgejo/releases/download/v$v/forgejo-src-$v.tar.gz.sha256"
# put the version and that sha256 in debian/upstream-tarball
dch -v "1:$v+mldsa2-1" -D UNRELEASED "Build the upstream $v release."
dpkg-buildpackage -b -us -uc
```

The key patch is two hunks in two files and will usually apply untouched;
the long-poll patch is larger and touches `FetchTask`, which upstream does
change. When either does not apply, `patch` says so and the build stops. Check `GITEA_COMPATIBILITY`
in the release's own `Makefile` against the one in `debian/rules` — it is
part of the version string the binary reports. Scan afterwards, because a new
upstream release or a new toolchain can add an advisory as easily as clear
one:

```sh
trivy rootfs --scanners vuln debian/forgejo/usr/bin
```

## Deploying it

Nothing here deploys, and the host that builds the package is the host that
serves the forge, so nothing here can. `roles/forgejo` in
`bobbalisa_public` installs it; restarting the service is a
separate, deliberate step. The procedure and the checks are in
`.forgejo/OPERATING.md`.

## Licence

`Forgejo` is MIT. The packaging in `debian/`, `patches/` and `.forgejo/` is
MIT as well; see `debian/copyright`.
