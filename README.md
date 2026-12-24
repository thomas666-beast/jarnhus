# Járnhús (`jarnhus`, alias `jh`)

A FreeBSD jail manager and declarative deployment tool, written from scratch in Go.
One binary. No daemon. No external jail manager. Everything it does is a FreeBSD
primitive you can read in the plan and run by hand: `jail(8)`, `jexec(8)`, `zfs(8)`,
`pf(4)`, `pkg(8)`, `sysrc(8)`, `service(8)`.

**Priorities, in order:** jail management, deployment, developer workflow, lifecycle updates.

**Design rules**

- Transparent: no hidden state machine. What `plan` prints is what `up` does.
- Idempotent: running `up` twice changes nothing the second time.
- Explicit failures: a failed step stops the run and says what to do next. Nothing is rolled back silently.
- Safe by default: existing jails are snapshotted on ZFS before they are changed.
- Shared-IP and VNET networking are both supported. VNET is the default.

---

## Contents

1. Status
2. Requirements and build
3. Quick start
4. The spec file (`jarnhus.yaml`)
5. Commands
6. How `up` works
7. Networking and PF
8. Snapshots and rollback
9. Upgrading a release
10. A complete example stack
11. Troubleshooting
12. Comparison with Bastille and CBSD
13. Roadmap

---

## 1. Status

Honest state of the project as of 24 December 2026.

| Area | State |
|---|---|
| Jail lifecycle (create, start, stop, destroy), state file, `--dry-run` | Implemented and tested on a real host |
| Shared-IP and VNET networking, PF integration (NAT, port forwarding) | Implemented and verified by hand |
| YAML `plan`, `diff`, `up` | Implemented and verified |
| `packages`, `services`, `files` (single files), `run` steps | Implemented and verified (nginx jail works) |
| `depends_on` ordering, `params` (extra `jail.conf` lines) | Implemented |
| Database jail (PostgreSQL via `run` step and `files`) | Implemented; the setup script was corrected to use `oneinitdb` / `onestart` |
| Snapshot-first updates (`snapshot`, `snapshots`, `rollback`, `up` pre-snapshot, `--no-snapshot`) | Code and unit tests written; needs a run on the host |
| Directory copy, `process:` (generated rc.d service), `notify:` (restart on change) | Code and unit tests written; needs a run on the host |
| In-place changes to network or release, release upgrade command | Not implemented. `up` refuses and tells you |
| Resource limits (`rctl`), clone, export/import, bulk targeting | Not implemented |

Items marked "needs a run on the host" compile against the project layout but have not been reported
as run yet. Run the checks in section 2 before relying on them.

---

## 2. Requirements and build

- FreeBSD 15.x host (examples use 15.1-RELEASE). Root is required for anything that changes the system.
- ZFS is recommended. Without it, everything works except snapshots, which warn and continue.
- Go toolchain and `gmake` to build.
- `pf` enabled. **Do not run `ipfw` at the same time** (see Troubleshooting).

```sh
gofmt -w internal && go vet ./... && go test ./... && gmake build
```

The binary is `./bin/jarnhus`.

Host defaults (network defaults such as the bridge, interface and gateway) live in
`/usr/local/etc/jarnhus/config.yaml`. A jail in the spec then needs only its own `ip`.

---

## 3. Quick start

```sh
# 1. Preview what the spec would do
sudo ./bin/jarnhus plan

# 2. Apply it (asks for confirmation; snapshots existing ZFS jails first)
sudo ./bin/jarnhus up

# 3. Dry run: print every command without running it
sudo ./bin/jarnhus --dry-run up

# 4. Run something inside a jail
sudo ./bin/jarnhus exec web -- service nginx status
```

---

## 4. The spec file (`jarnhus.yaml`)

```yaml
version: 1
jails:
  <name>:
    release: 15.1-RELEASE
    depends_on: [other-jail]
    network: { ip: 10.10.0.12/24, gateway: 10.10.0.1, interface: vtnet0, nat: true, ports: ["80:80"] }
    params: { allow.sysvipc: 1 }
    packages: [nginx]
    services: [nginx]
    files:
      - { src: ./scripts/hello.sh, dest: /root/hello.sh, mode: "0755" }
    run:
      - { name: hello, command: ["/root/hello.sh"], when: once }
    process:
      name: myapp
      command: ["/opt/app/venv/bin/python", "/opt/app/server.py"]
      workdir: /opt/app
      user: root
      env: { APP_ENV: production }
```

### Fields

| Field | Meaning |
|---|---|
| `version` | Spec version. Currently `1`. |
| `release` | FreeBSD release for the jail's userland. It must not be newer than the host kernel. |
| `depends_on` | Jails that must exist first. Controls create, provision and start order. Cycles and unknown names are rejected. |
| `network.ip` | Jail address with prefix, for example `10.10.0.11/24`. |
| `network.gateway`, `interface`, `nat` | VNET gateway, host interface, and whether outbound NAT is set up through PF. |
| `network.ports` | Port forwards as `"host:jail"`, for example `"80:80"`. |
| `params` | Extra `jail.conf` parameters, for example `allow.sysvipc: 1` (needed by PostgreSQL). |
| `packages` | Installed with `pkg` inside the jail. Already installed packages are skipped. |
| `services` | Enabled with `sysrc` and started. Held back until `run` steps finish, so a service starts only after its data exists. |
| `files` | Copied into the jail root. `src` is relative to the spec file. `dest` is an absolute path inside the jail. `mode` is octal. |
| `files[].src` as a directory | Every regular file inside is copied under `dest`. `.git`, `__pycache__` and `*.pyc` are skipped. Executable files stay `0755`, the rest are `0644`. |
| `files[].notify` | A service of this jail. If the file changes and the service is already enabled and running, it is restarted. |
| `run` | Commands executed inside the jail, in order. `when: once` (default) skips a step that already ran with the same command. `when: always` runs it every time. |
| `process` | A long-running command. Jarnhus generates `/usr/local/etc/rc.d/<name>`, which runs it under `daemon(8)` with restart on exit, a supervisor pidfile and a log at `/var/log/<name>.log`. The service is enabled and started like any other. |

### Process rules

- `command[0]` must be an absolute path.
- `workdir` must be a clean absolute path.
- Values must not contain `"`, `$`, a backtick, a backslash or a newline. This keeps the generated script safe.
- The generated rc script is managed by jarnhus. Manual edits are overwritten, and you must not list its path in `files`.

---

## 5. Commands

Global flags: `--dry-run` prints the commands without running them.

| Command | What it does |
|---|---|
| `jarnhus plan [-f jarnhus.yaml] [--prune]` | Shows what `up` would do. Changes nothing. |
| `jarnhus diff [-f jarnhus.yaml]` | Shows only drift that cannot be applied in place. |
| `jarnhus up [-f jarnhus.yaml] [--prune] [--no-snapshot]` | Applies the plan after confirmation. `--prune` destroys jails that are in state but not in the spec. |
| `jarnhus snapshot <jail> [name]` | Takes a ZFS snapshot of the jail's dataset. |
| `jarnhus snapshots <jail>` | Lists the jail's snapshots. |
| `jarnhus rollback <jail> <snapshot>` | Rolls back. The jail must be stopped, you confirm, and newer snapshots are destroyed (`zfs rollback -r`). |
| `jarnhus stop <jail>` | Stops a jail. |
| `jarnhus exec <jail> -- <command...>` | Runs a command inside a running jail. |

Run `jarnhus --help` for the complete list, including the jail lifecycle commands. `jh` is a shorter alias.

---

## 6. How `up` works

`plan` computes actions by comparing the spec with the state file and with what each jail actually has
(installed packages, enabled services, file hashes and modes, finished `once` steps). `up` then applies them in this order:

1. **create**: build the jail, write `jail.conf`, networking and PF rules, add `params`.
2. **change**: drift in release or network. This cannot be applied in place. `up` stops before changing anything and tells you to destroy and recreate or fix the spec.
3. **provision**: for existing jails, take a snapshot, then install packages, copy files, enable services, run steps, restart notified services.
4. **start**: start jails that are not running.
5. **destroy**: only with `--prune`, and each destroy asks for confirmation.

Within each kind, actions follow `depends_on` order.

Provisioning order inside one jail is fixed on purpose:

1. Install packages.
2. Copy files (so an rc script exists before it is enabled).
3. Start the jail if run steps are needed.
4. Run steps in order.
5. Enable and start services (they see the data the steps created).
6. Restart services named by `notify` on files that changed.

Plan symbols: `+` create, `~` change, `*` provision, `>` start, `-` destroy.

---

## 7. Networking and PF

- **VNET (default):** each jail gets its own network stack on an `epair` attached to a bridge (`bridge0` by default). `nat: true` sets up outbound NAT, `ports` sets up forwarding.
- **Shared IP:** the jail uses an alias on a host interface.
- PF rules are written by jarnhus. Port forwarding and NAT depend on `pf` being the active firewall.

---

## 8. Snapshots and rollback

On ZFS, `up` takes a snapshot named `pre-up` of every existing jail it is about to change.

```sh
sudo ./bin/jarnhus snapshot web before-test
sudo ./bin/jarnhus snapshots web
sudo ./bin/jarnhus stop web
sudo ./bin/jarnhus rollback web before-test
```

- A failed provisioning prints the exact stop and rollback commands. It never rolls back by itself.
- `--no-snapshot` skips snapshots.
- A jail not on ZFS prints a warning and continues without a snapshot.
- Snapshots cover the jail's filesystem only. Jarnhus state, `jail.conf` and PF files are not restored.
- Rollback destroys snapshots newer than the target.

---

## 9. Upgrading a release

Jarnhus has no `upgrade` command yet, and `up` refuses a changed `release:`. Do it by hand:

1. Upgrade the **host first** and reboot. A jail's userland must never be newer than the host kernel.
2. Snapshot the jail: `jarnhus snapshot app pre-upgrade`.
3. For a jail built from a base tarball, run from the host:

```sh
freebsd-update -j app -r 15.2-RELEASE upgrade
freebsd-update -j app install
service jail restart app
freebsd-update -j app install
service jail restart app
```

4. For a major release change, reinstall packages: `pkg -j app upgrade -f`.
5. Jails built from base packages (pkgbase) never use `freebsd-update`. Use `pkg -r <jail root> upgrade` instead.

For a new minor or major version, creating a fresh jail is often easier than upgrading one.

---

## 10. A complete example stack

Three jails: `web` (nginx, reverse proxy), `app` (Python process on port 8000), `db` (PostgreSQL).

```yaml
version: 1
jails:
  web:
    release: 15.1-RELEASE
    depends_on: [app]
    network:
      ip: 10.10.0.10/24
      gateway: 10.10.0.1
      interface: vtnet0
      nat: true
      ports: ["80:80"]
    packages: [nginx]
    services: [nginx]
    files:
      - src: ./scripts/hello.sh
        dest: /root/hello.sh
        mode: "0755"
      - src: ./nginx/nginx.conf
        dest: /usr/local/etc/nginx/nginx.conf
        notify: nginx
    run:
      - name: hello
        command: ["/root/hello.sh"]
        when: once

  db:
    release: 15.1-RELEASE
    network: { ip: 10.10.0.11/24, gateway: 10.10.0.1, interface: vtnet0, nat: true }
    params: { allow.sysvipc: 1 }
    packages: [postgresql17-server]
    services: [postgresql]
    files:
      - { src: ./scripts/pg-setup.sh, dest: /root/pg-setup.sh, mode: "0700" }
      - { src: ./secrets/db-password, dest: /root/db-password, mode: "0600" }
    run:
      - name: pg-setup
        command: ["/root/pg-setup.sh", "10.10.0.11", "10.10.0.0/24", "app", "app"]

  app:
    release: 15.1-RELEASE
    depends_on: [db]
    network: { ip: 10.10.0.12/24, gateway: 10.10.0.1, interface: vtnet0, nat: true }
    packages: [python311]
    files:
      - { src: ./app, dest: /opt/app, notify: myapp }
    run:
      - name: venv
        command: ["/usr/local/bin/python3.11", "-m", "venv", "--without-pip", "/opt/app/venv"]
    process:
      name: myapp
      command: ["/opt/app/venv/bin/python", "/opt/app/server.py"]
      workdir: /opt/app
      env: { APP_ENV: production, DB_HOST: "10.10.0.11" }
```

Project layout:

```
jarnhus.yaml
app/server.py
nginx/nginx.conf
scripts/hello.sh
scripts/pg-setup.sh
secrets/db-password        # keep out of git
```

`scripts/pg-setup.sh` initialises PostgreSQL with `service postgresql oneinitdb`, appends the listen address
and a `scram-sha-256` rule to `postgresql.conf` and `pg_hba.conf`, starts it with `onestart`, then creates the role and
database. It uses the `one*` forms because the service is only enabled after the run step finishes.

Apply it:

```sh
sudo ./bin/jarnhus --dry-run up
sudo ./bin/jarnhus up
curl http://localhost/
```

Day-two workflow: edit `app/server.py`, run `sudo ./bin/jarnhus up`. The plan shows the changed file and
`restart myapp`. Existing jails are snapshotted first.

---

## 11. Troubleshooting

**VNET NAT or port forwarding does not work.** Check whether `ipfw` is enabled (`sysrc firewall_enable`).
It conflicts with PF. Set `firewall_enable="NO"`, keep `pf_enable="YES"`, and verify after a reboot.

**`Cannot 'initdb' postgresql. Set postgresql_enable to YES`.** The setup script used `initdb` and `start`.
Use `oneinitdb` and `onestart`, since jarnhus enables the service after the step.

**`up` says a jail differs in ways that cannot be applied in place.** Release and network changes are not applied
in place. Destroy and recreate the jail, or revert the spec.

**A step failed halfway.** A failed step is not recorded as done, so the next `up` runs it again. If the jail has a
`pre-up` snapshot, the error prints the stop and rollback commands.

---

## 12. Comparison with Bastille and CBSD

Based on each project's documentation as of December 2026. This compares design, not a benchmark.

### In one sentence each

- **Járnhús:** a declarative planner. Describe a whole stack in one YAML file, preview the diff, apply it idempotently.
- **Bastille:** a shell jail manager with imperative commands and `Bastillefile` templates. Mature, hardened defaults, large template ecosystem.
- **CBSD:** a full virtualization framework for jails, bhyve, Xen and QEMU, with a database, clustering, an API and a web UI. The most feature-rich and the steepest to learn.

### Feature table

| Area | Járnhús | Bastille | CBSD |
|---|---|---|---|
| Scope | Jails | Jails | Jails, bhyve, Xen, QEMU |
| Implementation | Go, single binary | POSIX shell, no dependencies | Shell and C, SQLite database for jail metadata |
| Interface | CLI and YAML spec | CLI, `Bastillefile` templates | CLI, dialog TUI, `CBSDfile`, web UI (ClonOS) and API |
| Declarative whole stack | Yes: `plan`, `diff`, `up` | No, imperative per jail | Partial: `CBSDfile` with `cbsd up` and `cbsd destroy` |
| Preview before change | Yes, plan plus `--dry-run` | No | No |
| Idempotent re-apply | Yes, per package, file, service and step | Re-runs template steps | Depends on the method |
| Dependency ordering | `depends_on` with cycle detection | Not built in | Can control jail start order |
| Where config lives | YAML you keep in git | Template directories, jail directories | CBSD database and generated `jail.conf` |
| VNET | Yes (default) | Yes, dynamic `epair` handling | Yes, plus other network modes |
| Firewall | PF | PF | PF, ipfw, ipfilter |
| ZFS | Snapshot, list, rollback; pre-up snapshots | Thin and thick jails, clone, snapshot, export | Snapshot, clone, backup, export |
| Resource limits | Not yet | `rctl` limits | racct/rctl |
| Multi-host | No | No | Yes: node farm, migration |
| Hardened defaults | Not yet | Read-only root, default pf rules | Configurable profiles |
| Ecosystem | None yet | Hundreds of community templates | Large, with Puppet integration and distribution kits |
| Maturity | New | Mature, in the ports tree | Oldest of the three, in the ports tree |
| Learning curve | Low: one file | Low | High |

### Where Járnhús is different

- **The plan is the product.** You see exactly what changes before it changes, and a second run is a no-op.
- **The stack is one file.** Ordering, ports, files, services and the app process are described together, not as a sequence of commands you must remember.
- **Updates are snapshot-first.** An existing ZFS jail is snapshotted before provisioning, and failures print the rollback commands.
- **No hidden database.** State is a small file, and every action is a FreeBSD command visible in the plan.

### Where the others are ahead

- **Bastille:** resource limits, clones, export/import, targeting many jails with one command, community templates, read-only root, and years of production use.
- **CBSD:** virtual machines, multi-node clusters and migration, a web UI, an API, and many more jail options.
- **Both:** a larger user base, documentation and community support.

### Which to choose

- Pick Járnhús if you want a reviewable, repeatable description of a stack on one host and value a preview before every change.
- Pick Bastille if you want a mature jail manager with templates and do not need whole-stack planning.
- Pick CBSD if you need VMs, several hosts, or a web UI alongside jails.

---

## 13. Roadmap

1. Verify snapshot, directory copy, `process:` and `notify:` on the host, then commit.
2. `jarnhus upgrade <jail> <release>`: snapshot, `freebsd-update -j`, restart, update state.
3. Address substitution in the spec, for example `{{ jails.db.ip }}`.
4. In-place network and parameter changes.
5. `--json` output for `plan`.
6. `rctl` resource limits, clone and export/import.
7. A preflight check for ipfw versus PF, forwarding and anchors.
8. Autostart at boot.

---

## License and contributing

Add your license here. Run `gofmt -w internal && go vet ./... && go test ./...` before every commit.
