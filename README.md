# modules

Ansible module execution protocol plus the core module library.

Part of [go-ansible](https://github.com/go-ansible) — a pure-Go (CGO=0),
functional-parity port of [Ansible](https://www.ansible.com/).

[![CI](https://github.com/go-ansible/modules/actions/workflows/ci.yml/badge.svg)](https://github.com/go-ansible/modules/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/go-ansible/modules.svg)](https://pkg.go.dev/github.com/go-ansible/modules)
[![License](https://img.shields.io/badge/license-BSD--3--Clause-blue.svg)](LICENSE)

## Usage

```go
reg := modules.Default() // pre-populated with the built-in module set

res, err := reg.Run(ctx, "copy", conn, map[string]any{
    "src": "app.conf", "dest": "/etc/app.conf", "mode": "0644",
})
if res.Failed {
    // res.Msg explains why
}
```

`conn` is a `github.com/go-remoteexec/transport.Connection` — local, SSH
or WinRM. The WinRM one reaches a Windows host, though most modules here
compose POSIX shell and so will not run against one; the `ansible.windows`
family is not ported.
Unlike real Ansible, a module here runs its logic on the control node and
reaches the target only through the connection's `Exec`/`Put`/`Fetch`
primitives — no Python, no script copied to the target. `reg.Names()` lists
every registered module name; `reg.Register` adds or overrides one.

## Which collection a module came from

`Collection(name)` answers `"ansible.builtin"`, `"ansible.posix"` or
`"community.general"`, and `FQCN(name)` builds the name real `ansible-doc`
prints — `community.general.rocketchat`, `ansible.posix.synchronize`.

It exists because a consumer printing a qualified name had no way to get it
right, and the wrong name was worse than cosmetic: `NormalizeName` strips any
known prefix, so `ansible.builtin.rocketchat` ran *here* and real Ansible
rejects it. Our own `ansible-doc` was handing out a name that only works on us,
and nothing local could tell you.

The three lists were measured on 2026-10-18 by intersecting `Default().Names()`
with `ansible-doc -l <collection> -t module` from real ansible-core 2.21.4 — 62,
14 and 500 names then, 62, 14 and 525 on 2026-12-13 (601 registered names, read
from `Default().Names()` by `TestMeasuredFigures`), disjoint, their union
exactly the registry. Both properties are asserted, so a module added without
an entry fails the build rather than silently becoming `ansible.builtin`, which
is how the old assumption survived 539 modules on 2026-12-13 (514 when it was
first measured, 2026-10-18).

`ansible.builtin` has 71 modules; the nine missing here (`add_host`,
`group_by`, `meta` and the `import_*`/`include_*` family) are playbook
constructs rather than remote modules, and live in
[`playbook`](https://github.com/go-ansible/playbook) — where real Ansible keeps
them too.

## Redfish: where the BMC request leaves from

`redfish_command`, `redfish_config` and `redfish_info` run DMTF's `redfishtool`
on the **target** through the connection by default, so the request to the BMC
leaves from the target's network, as it does in real Ansible (which runs the
module on the target). That is unchanged.

An operator can instead ask for the in-process
[go-redfish](https://github.com/go-redfish/redfish) client: the request then
leaves from the **control node**, the connection is not used and `redfishtool`
is not needed on the target. It is stated, never inferred from the connection.
The switch is the key `_goansible_redfish_backend: go-redfish`
(`modules.RedfishBackendKey`), which the engine passes in the module's args the
way it passes `_ansible_diff`; its name is deliberately outside real Ansible's
`_ansible_*` namespace. Any other value than `redfishtool` or `go-redfish` is
refused. An engine that includes go-ansible/playbook#215 sets it from the
variable `goansible_redfish_backend` (inventory, play vars or `-e`), which real
Ansible ignores. Without that engine, the only way is a task argument, and a
playbook using it is **not portable**: real Ansible refuses a parameter outside
the module's argument_spec.

Both backends check the arguments the way real does, with real's messages:
`username` and `auth_token` are mutually exclusive, `username` and `password`
go together, and one of `username` or `auth_token` is required. `baseuri` is a
host (`host[:port]`), since real builds `https://` + `baseuri`; a value with
a scheme is refused.

On that backend `auth_token` works (the default path refuses it, since
redfishtool takes a token only on argv), every command of the three modules is
implemented, `validate_certs` defaults to true and `ca_path` names the CA. The
password and the token stay in this process's memory. Its results were
compared with real `ansible-core` and `community.general` on the same mock BMC
(`redfish_interop_test.go`; run with `ansible` on `PATH` and
`ANSIBLE_COLLECTIONS_PATH` pointing at a `community.general` checkout; the test
skips without them, and fails instead when `ANSIBLE_REQUIRE` is set); the rows
where the two differ are listed, with the reason, in that file.

## Security

A module here composes a shell command, so a value that reaches a command
string reaches a shell. Three controls, all mechanical rather than careful:

- **Quoting.** Every interpolated value goes through this package's
  `shellQuote` — **1 415 call sites in 624 non-test files** on
  2026-11-01, and 1 720 counting the tests. *Being careful* does not
  scale to that, and a missed site is indistinguishable from a deliberate
  one until somebody looks.

  The figures used to be quoted as "1 718 call sites across 620 non-test
  files", which paired the total *including tests* with the count of
  files *excluding* them — two measures of different populations read as
  one. They drift with every batch, so they are given with the thing
  that produced them rather than as a number to trust:

  ```sh
  go run ./countsites -dir . -literal 'shellQuote('
  ```
- **Credentials in the environment**, via `transport`'s `ExecWithEnv`, which
  is what real Ansible does with `run_command`'s `environ_update`. Never a
  secret in `argv`, where `ps` shows it to every local user.
- **Credentials on stdin** for the HTTP modules, which have no vendor CLI
  and so reach their API with `curl` on the target. The command is only
  `curl -s -K - --max-time N -w …`: the url, the headers, the body and any
  `user =` basic-auth pair travel through curl's config file on **stdin**.
  A webhook url often *is* the credential — `rocketchat`'s token is two of
  its path segments — so this is not only about `-u` and `-H`. The test
  helper `assertSecretsOffArgv` carries its own control: each secret must
  appear on stdin, so it cannot pass on a module that simply never sent
  one.

Stdin keeps a credential out of `argv`; it does not make the value safe by
itself, and v0.95.1 fixed the half that was missing. curl reads **one option
per physical line**, and the function quoting values into that config escaped
only backslash and double quote — its own comment said "no embedded newlines",
which was true of the one caller it was written for and of none of the callers
added since. A value carrying a newline therefore ended its directive and
opened another: measured on curl 8.7.1, a url of
`file:///etc/hosts\nurl = file:///etc/passwd\n#` makes curl perform **two**
transfers, the second of a file the caller never named. The escape now covers
all five sequences curl accepts inside quotes, a control character in a url,
header, query parameter or basic-auth pair is refused before anything runs,
and `TestRealCurlDoesNotActOnAnInjectedDirective` holds it against the real
binary with its own neuter — it fails if the old escape stops leaking.

An audit of this library found one breach of each of the first two, both
fixed in v0.80.0 and v0.80.1: `async_status`'s `jid` was interpolated **unquoted** into an
`rm -rf`, and `keyring` built its passwords into a *two-statement* command,
where the shell cannot `exec` away and holds them in its `argv`. The port's
remaining unavoidable exposures — macOS `security`'s own `argv`, and two
vendor CLIs with an irreducible token flag — are named, with the measurement
behind each.

The full writeup, including the measured `ps`-visibility boundary and the
three lessons that generalise beyond these two defects, is on
[the Security page](https://go-ansible.github.io/docs/security/).
