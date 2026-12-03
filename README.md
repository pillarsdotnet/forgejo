<!--
Copyright (c) 2026 Robert August Vincent II <pillarsdotnet@gmail.com>
Co-author: Claude Code.
-->

# `Forgejo`, patched to accept a post-quantum SSH key

This repository builds the `Forgejo` that `forgejo.bobbalisa.org` runs: the
current upstream release, plus one patch so that it accepts the estate key
`id_pillarsdotnet`, which is an `ssh-mldsa44-ed25519` key — the hybrid
ML-DSA-44 and Ed25519 composite algorithm that OpenSSH 10.6 generates. A
release `Forgejo` rejects such a key and no `app.ini` setting admits it. The
result is a Debian package in the
[package registry](https://forgejo.bobbalisa.org/pillarsdotnet/-/packages),
built by `.forgejo/workflows/registry.yml` on every push that changes
`debian/changelog`.

`debian/rules` downloads the source release that `debian/upstream-tarball`
names and checks its `sha256`, applies the patch in `patches/forgejo`,
replaces the vendored `golang.org/x/crypto` with the `Gerrit` change that
`debian/upstream-crypto-cl` pins, builds with a `GOTOOLCHAIN` pinned to Go
1.27, proves the result accepts such a key, and installs it as
`/usr/bin/forgejo`.

**Installing the package does not deploy it.** The running service is
`ExecStart=/usr/local/bin/forgejo`, written by `roles/forgejo` in
`kubuntu_bootstrap_ansible`, which downloads an upstream release binary of
its own. Adopting this package means changing that role. Until somebody
does, this repository publishes a package nothing installs — see
[Deploying it](#deploying-it).

## What the patch is, and why configuration cannot replace it

Two lines, in `patches/forgejo`:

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
which the hand-built binary on `racknerd` was built from, failed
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

Upstream's `static-executable` target would make the series question moot and
is still not used. The static link alone needs 1.5 GB resident, against a
build that already peaks within 2% of what the runner allows; `libc6 (>=
2.34)` buys the same portability for nothing.

The source release is used rather than a clone of the tag because it ships
the frontend already built, so no node toolchain is involved. A clone would
need `make frontend`, which means `npm install` on every build.

## Build it on real disk, and watch the margin

The build peaks at **2.06 GB** against the runner's 2 GB job container and
touches 7 MB of swap getting there, in 3m18s. Measured on `ext4` in a
container held to `--cpuset-cpus=0-3 --memory=2g`, which is what the runner
passes. It fits, and not by much.

**Do not build this from a tmpfs.** A Go module cache on `tmpfs` is
`shmem` that the kernel cannot reclaim and can only swap, where the same cache on a real
filesystem is ordinary page cache the kernel reclaims under pressure. The
difference is not marginal: the identical recipe that peaks at 2.06 GB with
7 MB of swap on `ext4` exhausts both the 2 GB container and all 2 GB of swap
it is allowed, and is OOM-killed, when the work tree sits on `/tmp`. Every
number in this section was wrong once for that reason. The runner's work directory
on `racknerd` is `ext4`, so CI is fine; a scratch directory on a workstation
may well not be.

`-p=2` in `GOFLAGS` is there to leave CPU for the forge, which the same
four-core host serves, and not to make the build fit. It barely moves the
peak, because the peak is cache rather than compiler heap.

`go mod tidy` is in `debian/rules` for the same reason it looks like it
should not be. It is cheap — 3.6 s at 55 MB peak RSS, measured — and what
is expensive is the module downloading that happens with or without it. It
is also not optional: `go get` alone leaves a `go.sum` that builds the
binary but not the test files, and `go generate ./...` loads those, so
`generate-backend` fails _after_ writing all four `bindata` files. That reads
like a `bindata` problem and is not one.

The real headroom question is not this build in isolation: it runs on a 4 GB
box beside a forge with `MemoryMax=2G`, plus the estate's authoritative DNS
and its mail. A cgroup bounds each of them and nothing bounds the sum.

## The version carries an epoch

`1:17.0.2+mldsa1-1~ppa1`. The epoch is there because `racknerd` has
`deb.griffo.io` enabled, which publishes its own `forgejo` package — 15.0.12
today. Without an epoch, the day that repository ships a `Forgejo` newer
than this one, apt takes it as an ordinary upgrade, the patch goes away, and
the symptom is the silent one above. An epoch means no `forgejo` package without an
epoch, from anywhere, can present itself as an upgrade.

The `+mldsa1` is this packaging's own revision of the patch set against an
unchanged upstream. Bump it when the patch changes but `Forgejo` has not.

## Taking a new upstream release

Three files, then a build:

```sh
v=17.0.3   # the new upstream release
curl -fsS "https://codeberg.org/forgejo/forgejo/releases/download/v$v/forgejo-src-$v.tar.gz.sha256"
# put the version and that sha256 in debian/upstream-tarball
dch -v "1:$v+mldsa1-1" -D UNRELEASED "Build the upstream $v release."
dpkg-buildpackage -b -us -uc
```

The patch is two hunks in two files and will usually apply untouched; when
it does not, `patch` says so and the build stops. Check `GITEA_COMPATIBILITY`
in the release's own `Makefile` against the one in `debian/rules` — it is
part of the version string the binary reports. Scan afterwards, because a new
upstream release or a new toolchain can add an advisory as easily as clear
one:

```sh
trivy rootfs --scanners vuln debian/forgejo/usr/bin
```

## Deploying it

Nothing here deploys. `roles/forgejo` in `kubuntu_bootstrap_ansible`
downloads an upstream release binary to `/usr/local/bin/forgejo` with
`force: false`, and the unit it writes runs that path. Adopting this package
means pointing `forgejo_binary` at `/usr/bin/forgejo` and replacing that
`get_url` task with the package — and, on `racknerd`, deciding what to do
about the `deb.griffo.io` source, which the epoch neutralises but does not
remove.

The order matters, because the forge hosts the registry that holds its own
next version. Install the package first and confirm `forgejo --version`
reports the `mldsa-pq2` string; only then restart the service. The binary it
replaces should be kept until the key has been proved to work, which is what
`/usr/local/bin/forgejo.bak-20261130-225657` is on `racknerd` now.

Verify a deploy with: the service active, `/` → 303, `/api/v1/version` →
200, the Debian registry's `dists/stonking/Release` → 200, and a git clone
over SSH with the post-quantum key. **Pin DNS when verifying**
(`curl --resolve`): a transient resolver failure once made every name-based
check read as an outage and aborted a deploy that was in fact fine.

## Licence

`Forgejo` is MIT. The packaging in `debian/`, `patches/` and `.forgejo/` is
MIT as well; see `debian/copyright`.
