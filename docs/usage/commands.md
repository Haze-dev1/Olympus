# CLI Commands

The Olympus command-line interface is `olym`.

Run `olym --help`, `olym -h` or `olym help` for the command list and first-run steps. Run `olym <command> --help` or `olym help <command>` for that command's options and defaults. Run `olym version` to print the CLI version. Help and `version` exit successfully without loading a stack or contacting a server. Running `olym` without arguments prints root help and exits 1.

Create `stack.yaml` and an adjacent `.env` containing the variables it references, then run `olym check`, `olym plan` and `olym apply`. The first check may fetch the recipe catalog and image pins to create `stack.lock`.

Options apply only to the commands listed below. Invalid options report the command's help invocation without echoing supplied values. Unexpected positional arguments and negative `-keep` values fail before loading the stack.

- `-f <file>`: path to the stack file (defaults to `stack.yaml`).
- `-recipes <directory>`: local recipe directory override (defaults to the locked catalog).
- `-o <directory>`: output build directory for `build` (defaults to `.olympus/build`).
- `-known-hosts <file>`: custom SSH `known_hosts` file.
- `-activator <file>`: explicit Linux activator binary for server commands. Release builds verify it against their embedded checksum; a development build without an embedded checksum refuses it unless `-unsafe-dev-activator` is passed.
- `-unsafe-dev-activator`: development builds only; explicitly allow uploading and running an activator that has no release checksum. Release builds always verify their embedded checksum and this flag changes nothing.
- `-out <file>`: `plan` only; save the plan so `apply <file>` can refuse to run if anything changed since.
- `-yes`: `apply` only; skip the confirmation prompt.
- `-keep <n>`: `gc` only; generations to keep (defaults to `server.keep` in the stack, then 5).
- `-json`: `status` only; print status as JSON.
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

Queries the target server over SSH to report tool state, health, container image, and active generation. If an unconfirmed activation has passed its deadline or no process holds the activation lock, `status` reports the interruption instead of listing potentially misleading tool states. It does not change the server. The next server write that takes the lock (for example, `olym gc`) will revert the transaction if it is still unfinished.

`--json` returns an object with a `tools` array (entries include `name`, `state`, `health`, `image`, and `generation`; empty when no tools can be reported), an optional `interrupted_activation` object with `phase` and `message` when an abandoned activation is detected, and an optional `recovery_required` boolean set to `true` whenever an uncommitted activation or rollback journal exists.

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

Instructs the server activator over SSH to revert the active generation to the previously deployed generation, restoring container configurations under health-checked supervision. Rollback refuses if a tool's secret names differ between the two generations (secret values are not kept); apply the older stack file instead. If store entries of the previous generation are missing on the server, rollback changes nothing and names them; apply the `stack.yaml` and `stack.lock` that produced that generation.

### Usage

```sh
olym rollback [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator

---

## gc

Executes garbage collection on the target server over SSH. Cleans up older inactive generations and unreferenced store files from `/var/lib/olympus/store/` while retaining active and recent generations.

### Usage

```sh
olym gc [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-keep n]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-keep`: generations to keep (defaults to `server.keep`, then 5)

---

## destroy

Tears down the deployed Olympus Compose project and stops all containers on the target server over SSH. Asks for confirmation before removing containers. The prompt states whether project volumes and server data will be kept or permanently deleted. When data is kept, the output lists the names of the kept volumes.

### Usage

```sh
olym destroy [-f stack.yaml] [-known-hosts known_hosts] [-activator file] [-unsafe-dev-activator] [-delete-data]
```

### Flags

- `-f`: path to stack file
- `-known-hosts`: path to custom SSH `known_hosts` file
- `-activator`: explicit Linux activator binary
- `-unsafe-dev-activator`: allows an unsigned development activator
- `-delete-data`: also delete the project's volumes and data
