> [!IMPORTANT]
> **This is a fork, not Forgejo.** Upstream is
> [codeberg.org/forgejo/forgejo](https://codeberg.org/forgejo/forgejo); report bugs
> and ask questions there, not here, unless they are about the changes below.
>
> It carries three changes on top of an upstream release, for one instance,
> `forgejo.bobbalisa.org`:
>
> - **`ssh-mldsa44-ed25519` public keys are accepted.** That is the hybrid ML-DSA-44
>   and Ed25519 composite algorithm OpenSSH 10.6 generates. A release Forgejo rejects
>   such a key in a type switch that runs before `MinimumKeySizes` is read, so no
>   `app.ini` setting can admit one. Needs a `golang.org/x/crypto` that implements the
>   algorithm, which no released version does yet, so **this commit does not compile
>   against released dependencies.**
> - **`FetchTask` is held open until a job exists** (`FETCH_TASK_WAIT_TIMEOUT`),
>   instead of answering "nothing to do" at once. Nothing pushes a job to a runner, so
>   without this the runner's `fetch_interval` is the whole latency of starting a job
>   and the whole cost of an idle one.
> - **Runners are tried in an order you set** (`FETCH_TASK_PREFERENCE_DELAY`), so a
>   fast machine takes what it has capacity for and smaller ones take the overflow.
>   Each runner carries an integer order, edited on its own page under Settings ->
>   Actions -> Runners; the lowest number is offered a job first, runners sharing a
>   number are offered it together, and each group behind waits one delay. The order
>   lives in the database, so it is UI state rather than anything `app.ini` or an
>   Ansible role can set.
>
> All three default to off and change nothing until configured. Only the runner order
> touches the schema, and it adds one column with a default of zero; an instance this
> fork has migrated will refuse to start an unpatched Forgejo until that migration's
> row is deleted from `forgejo_migration`, which the migration file spells out.
>
> **A fourth commit changes no behaviour and is the one most likely to conflict.**
> `make lint-go` was broken on this fork's own machines, and not by a finding:
> `golangci-lint` v2.12.1, which upstream pins, panics in `staticcheck`'s IR builder
> on Go 1.27's `internal/poll` and runs no linters at all. Bumping the pin to v2.16.0
> makes it run, and what it then reported was 30 findings in upstream's code that had
> been invisible while it crashed. They are fixed here -- 26 mechanical `strings.Cut`
> and `errors.AsType` rewrites from `golangci-lint --fix`, and three `//nolint`
> directives on API converters that must keep filling in a deprecated field. None of
> it is this instance's own code, so every line is a rebase conflict waiting for the
> day upstream fixes the same findings differently. It is carried anyway, because a
> lint target nobody can run is a lint target nobody runs.
>
> **These changes will not be offered upstream, and should not be.** They are
> partially authored by a large language model, which their `Co-Authored-By` trailers
> record. Forgejo's own `CONTRIBUTING.md` states that the project "does not accept any
> works (code, documentation, ...) that are partially or fully authored by coding
> agents or similar software based on large language models (LLM), diffusion models,
> or similar technology (often called 'AI')". That is the project's call to make, and
> this fork exists to be rebased onto each release rather than to stage pull requests.
>
> Forgejo is GPLv3 and its terms are unchanged here: forking, modifying and running it
> is what the licence provides for. The canonical copy of this fork lives on
> `forgejo.bobbalisa.org`; anything on GitHub is a mirror. The Debian packaging that
> builds it is a separate repository, `forgejo-debian`.
>
> Everything below this box is upstream's own README.

<div align="center">
    <img src="./assets/logo.svg" alt="" width="192" align="center" />
    <h1 align="center">Welcome to Forgejo</h1>
</div>

Hi there! Tired of big platforms playing monopoly?
Providing Git hosting for your project, friends, company or community?
**Forgejo** (/for'd&#865;ʒe.jo/ inspired by forĝejo – the Esperanto word for *forge*) has you covered with its intuitive interface,
light and easy hosting and a lot of built-in functionality.

Forgejo was [created in 2022](https://forgejo.org/2022-12-15-hello-forgejo/)
because we think that the project should be owned by an independent community.
If you second that, then Forgejo is for you!
Our promise: **Independent Free/Libre Software forever!**

## What does Forgejo offer?

If you like any of the following, Forgejo is literally meant for you:

- Lightweight: Forgejo can easily be hosted on nearly **every machine**.
  Running on a Raspberry? Small cloud instance? No problem!
- Project management: Besides Git hosting, Forgejo offers issues,
  pull requests, wikis, kanban boards and much more to **coordinate with your team**.
- Publishing: Have something to share? Use **releases** to host your software for download,
  or use the **package registry** to publish it for docker, npm and many other package managers.
- Customizable: Want to change your look? Change some settings?
  There are many **config switches** to make Forgejo work exactly like you want.
- Powerful: Organizations & team permissions, CI integration, Code Search, LDAP, OAuth and much more.
  If you have **advanced needs**, Forgejo has you covered.
- Privacy: From update checker to default settings: Forgejo is built to be **privacy first** for you and your crew.
- Federation: (WIP) We are actively working to connect software forges with each other through **ActivityPub**,
  and create a collaborative network of personal instances.

## Learn more

Dive into the [documentation](https://forgejo.org/docs/latest/), subscribe to releases and blog post on [our website](https://forgejo.org), <a href="https://floss.social/@forgejo" rel="me">find us on the Fediverse</a> or hop into [our Matrix room](https://matrix.to/#/#forgejo-chat:matrix.org) if you have any questions or want to get involved.

## License

Forgejo is distributed under the terms of the [GPL version 3.0](LICENSE) or any later version.

The agreement for this license [was documented in June 2023](https://codeberg.org/forgejo/governance/pulls/24) and implemented during the development of Forgejo v9.0. All Forgejo versions before v9.0 are distributed under the MIT license.

## Get involved

If you are interested in making Forgejo better, either by reporting a bug or by changing the governance, please [take a look at the contribution guide](CONTRIBUTING.md).
