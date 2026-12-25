# CLI Commands

The Olympus command-line interface is `olym`.

Run `olym --help`, `olym -h` or `olym help` for the command list and first-run steps. Run `olym <command> --help` or `olym help <command>` for that command's options and defaults. Run `olym version`, `olym --version` or `olym -v` to print the CLI version. Help and `version` exit successfully without loading a stack or contacting a server. Running `olym` without arguments prints root help and exits 1.

Create `stack.yaml` and an adjacent `.env` containing the variables it references, then run `olym check`, `olym plan` and `olym apply`. The first check may fetch the recipe catalog and image pins to create `stack.lock`.

Options apply only to the commands listed below. Invalid options report a safe hint and the command's help invocation without echoing unknown flag names or supplied values. Unexpected positional arguments and negative `-keep` values fail before loading the stack.

- `-f <file>`: path to the stack file (defaults to `stack.yaml`).
- `-recipes <directory>`: local recipe directory override (defaults to the locked catalog).
- `-o <directory>`: output build directory for `build` (defaults to `.olympus/build`).
- `-known-hosts <file>`: custom SSH `known_hosts` file.
- `-activator <file>`: explicit Linux activator binary for server commands. Release builds verify it against their embedded checksum; a development build without an embedded checksum refuses it unless `-unsafe-dev-activator` is passed.
- `-unsafe-dev-activator`: development builds only; explicitly allow uploading and running an activator that has no release checksum. Release builds always verify their embedded checksum, hide this flag from `--help`, and ignore it.
- `-out <file>`: `plan` only; save the plan so `apply <file>` can refuse to run if anything changed since.
- `-yes`: `apply`, `rollback` and `destroy`; skip the local confirmation prompt (server confirmation during `apply` and `rollback` remains mandatory).
- `-keep <n>`: `gc` only; generations to keep (defaults to `server.keep` in the stack, then 5).
- `-json`: `status` and `gc`; print JSON instead of human-readable output.
- `-delete-data`: `destroy` only; also delete the project's volumes and data.
- `--detailed-exitcode`: `plan` only; exit 2 when the plan finds changes.

Single and double dashes are interchangeable (`-yes` and `--yes`). Options may follow the saved-plan filename. `--` ends option parsing, so `olym apply -- -plan.json` treats `-plan.json` as a filename.

---

## check

Validates the stack configuration file, verifies recipe definitions, and ensures all secret variables referenced in the stack exist in an adjacent `.env` file without resolving their values. Secret variables are loaded only from that `.env` file (never from the process environment); duplicate keys, malformed quotes, and values containing null bytes, carriage returns, or line feeds are rejected. If `stack.lock` does not exist, `check` generates it by resolving the catalog revision and container image index digests.

Fetching a catalog is bounded at 10,000 tar entries and 272 MiB (285212672 bytes) of expanded data. The count includes directory entries and files outside the selected recipe path, so a large monorepo can fail with `catalog: extract {owner repo recipes }: tarball has more than 10000 entries` or `catalog: extract {owner repo recipes }: expanded tarball exceeds 285212672 bytes`. Use a smaller catalog repository or a local `-recipes` override, which skips catalog fetching.

### Usage

```sh
olym check [-f stack.yaml] [-recipes recipes]
```

### Flags

- `-f`: path to stack file
- `-recipes`: path to local recipe directory override

---

## build

Evaluates the stack locally into a reproducible generation and writes Compose definitions, container files, and a content-addressed manifest to the specified output directory. Does not evaluate runtime secrets.

### Usage

```sh
olym build [-f stack.yaml] [-recipes recipes] [-o .olympus/build]
```

### Flags

- `-f`: path to stack file
- `-recipes`: path to local recipe directory override
- `-o`: destination directory for build output (defaults to `.olympus/build`)

---

## update

Refreshes pins in `stack.lock` from remote sources. Resolves the latest catalog revision from GitHub and queries container registries for updated multi-architecture index digests for all tools in the stack. Images already pinned by digest keep their digest, but their index is fetched to record the platforms the apply preflight needs; a mismatch between the pinned digest and the registry's manifest fails the update. The catalog fetch limits described under `check` apply. Requires remote catalog (fails if `-recipes` is provided).

### Usage

```sh
olym update [-f stack.yaml]
```

### Flags

- `-f`: path to stack file

---

## plan

Evaluates the desired generation locally, connects to the target server over SSH, executes a read-only preflight check, inspects the current generation on the server, and prints a diff showing container and file changes.

For changed YAML, TOML and JSON configuration, the diff can show escaped key paths. Use this detail only for formats whose keys are safe metadata. If the installed activator cannot be verified or cannot supply a verified file within the read budget, the diff shows the file path.

If a tool's recipe takes a provider key, such as `model-key`, and the stack gives none, `plan` warns that the tool will start logged out until you log in interactively. The warning does not block `apply` or change the exit code.

When `--detailed-exitcode` is passed, `olym plan` exits with status code `2` if differences are detected, or `0` if there are no changes.

### Usage

```sh
olym plan [-f stack.yaml] [-recipes recipes] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-out plan.json] [--detailed-exitcode]
```

### Flags

- `-f`: path to stack file
- `-recipes`: path to local recipe directory override
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-out`: save the plan (mode 0600) for a later `olym apply plan.json`
- `--detailed-exitcode`: exit code 2 when changes are present

---

## apply

Deploys the evaluated generation to the target server over SSH. Runs preflight checks, uploads the generation manifest and container files, uploads the server activator, passes secret values securely over standard input, and activates the new generation. If health checks fail or the CLI does not confirm, the activator rolls back to the previous generation.

An optional saved plan (from `olym plan -out plan.json`) may be supplied. Apply refuses it if the generation, the server's current generation or the secrets changed since the plan was saved.

### Usage

```sh
olym apply [plan.json] [-f stack.yaml] [-recipes recipes] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-yes]
```

### Flags

- `-f`: path to stack file
- `-recipes`: path to local recipe directory override
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-yes`: skip the confirmation prompt

---

## status

Queries the target server over SSH to report tool state, health, uptime, bound ports, active generation, and copyable SSH tunnel and inspection commands. Both `status` and the summary after `apply` quote the SSH key path and include any explicit `-known-hosts` path. The inspection examples use the first listed tool.

While an activation or rollback is actively running, `status` prints the in-progress stage instead of reporting an empty deployment. If an unconfirmed activation has passed its deadline or no process holds the activation lock, `status` reports the interruption instead of listing potentially misleading tool states. It does not change the server. The next server write that takes the lock (for example, `olym gc`) will revert the transaction if it is still unfinished.

`--json` returns an object with a `tools` array (entries include `name`, `state`, `health`, optional `uptime`, optional `ports`, `image`, and `generation`; empty when no tools can be reported), an optional `in_progress` message while an activation is running, an optional `interrupted_activation` object with `phase` and `message` when an abandoned activation is detected, and an optional `recovery_required` boolean set to `true` whenever an uncommitted activation or rollback journal exists.

### Usage

```sh
olym status [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-json]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-json`: print status as JSON

---

## rollback

Restores the previous generation with health checks and SSH confirmation. When the prompt names both generations, the server checks both numbers under the rollback lock. If either changed while you were deciding, the rollback stops. Run `olym rollback` again to review the new pair. With `-yes`, or if the CLI can only show a generic prompt, the server selects the previous generation under the lock.

Secret values are not versioned per generation. Current secrets stay active. To revert a rotation, update `.env` and run `olym apply`. If secret names or environment mappings differ, rollback refuses to proceed. If store entries are missing, rollback lists them. In either case, apply the `stack.yaml` and `stack.lock` that produced the older generation.

Older OpenCode configurations can write expanded credentials to disk. If rollback cannot verify the previous configuration’s `$schema` guard, it stops before starting containers. Correct the configuration and run `olym apply` with the updated CLI. Rotate any tokens that may already have been exposed.

### Usage

```sh
olym rollback [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-yes]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-yes`: skip the confirmation prompt

---

## gc

Keeps the current generation and the newest `-keep` generations on the server. Prints a plain-language summary by default. With `--json`, stdout contains one JSON object. An empty collection returns `{"generations":[],"entries":[],"freed_bytes":0}`.

| Field | Former name | Meaning |
| --- | --- | --- |
| `generations` | `Generations` | Numbers of removed generation links |
| `entries` | `Entries` | Names of removed items, including unreferenced store entries, removed-tool secret directories, old logs, old activator binaries and unused Olympus-built images |
| `freed_bytes` | `Freed` | Sum of deleted regular-file sizes in bytes, excluding Docker image storage |

Scripts must use the new field names. If the server returns an invalid summary, both output modes fail without printing the response.

### Usage

```sh
olym gc [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-keep n] [-json]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-keep`: generations to keep (defaults to `server.keep`, then 5)
- `-json`, `--json` print the collection summary as JSON.

---

## destroy

Tears down the deployed Olympus Compose project and stops all containers on the target server over SSH. Asks for confirmation (unless `-yes` is passed) before removing containers. The prompt states whether project volumes and server data will be kept or permanently deleted. When data is kept, the output lists the names of the kept volumes; when `--delete-data` is used, pulled Docker images remain in the host's Docker cache.

### Usage

```sh
olym destroy [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-delete-data] [-yes]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-delete-data`: also delete the project's volumes and data
- `-yes`: skip the confirmation prompt
