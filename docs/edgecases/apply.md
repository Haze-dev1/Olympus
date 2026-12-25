# Edge cases: plan and apply

Cases the core must handle in v1, and the intended behaviour. Each becomes a test once the core exists. Error wording is a proposal.

## CLI argument handling

| Case | Intended behaviour |
| --- | --- |
| Root or command help without a stack | Exit 0; show commands or command options without server access |
| An option belongs to another command | Fail before loading the stack; point to command help without echoing supplied values |
| `apply plan.json --yes` | Accept the option after the saved-plan filename |
| `apply -- --yes` | Treat `--yes` as a saved-plan filename; do not skip confirmation |
| A value-taking option has no value | Fail even after a saved-plan filename; never consume an inserted argument separator as its value |
| `destroy` with or without `--delete-data` | Keep the y/N gate; state the selected data retention policy in its prompt |

## Stack file and secrets

| Case | Intended behaviour |
| --- | --- |
| `${NAME}` has no value in `.env` or the environment | Fail before connecting; name the variable and every line that uses it |
| `.env` is missing | Fail if any `${...}` is used; say where `.env` was looked for |
| YAML type trap (`no`, `on`, `08` read as boolean or number) | Validation error naming the field and the expected type |
| Agent lists an MCP server not defined under `mcps:` | Fail; name the agent and the missing server |
| Recipe name not found in `recipes/` | Fail; suggest the closest recipe name |
| Recipe lacks support for MCP servers or skills the agent asks for | Warn and continue without that feature |
| Recipe lacks support for a channel the agent asks for | Fail, as specified by TRD section 6.1; supported channel rendering remains outside the first offline slice |
| `stack.yaml` pins a version different from `stack.lock` | Reject a changed image_tag with `run olym update`; update records the override and resolves the new digest |

## Offline input and generation safety

| Case | Intended behaviour |
| --- | --- |
| Unknown stack or recipe key | Fail with file, line and column |
| Duplicate tool name across agents and apps, or invalid tool-name syntax | Fail before building |
| Variable in a key or a field that is not secret-capable | Fail without echoing the input value |
| Template or managed destination escapes a recipe volume, including a prefix lookalike | Fail in recipe validation and recheck during evaluation |
| `runtime.shm_size` or `stop_grace_period` is malformed, zero or negative | Fail with the field and the expected size or positive duration |
| `runtime.seccomp` is a URL, absolute path, traversal, or the recipe has no volume | Fail in recipe validation; never fetch a remote profile |
| Seccomp profile changes | Hash it into the tool, upload the new store file and list the config path in `plan` |
| Source template or skill is a symlink, traverses `..`, or names a sensitive source file | Fail without reading the target |
| YAML aliases, anchors, tags, duplicate keys or extra documents | Reject; do not expand aliases or construct objects |
| MCP secret reference has no supplied recipe secret with an environment target | Fail in the test-recipe convention; real-tool delivery remains open |
| Two tool/volume pairs would have the same hyphen-concatenated name | Use an unambiguous underscore separator; keep the volumes distinct |
| Build directory has a valid Olympus manifest and changed inputs | Stage a complete sibling generation, atomically replace the tool-owned directory, and remove stale files |
| Build directory exists without a valid Olympus manifest, even if empty | Refuse and preserve it |
| Staging fails while replacing owned output | Keep prior output intact and clean up staging |
| Integer config value or int64 above 2^53 in a managed seed | Preserve its exact integer value through YAML, TOML and JSON rendering |
| Identical generation is built into its existing directory | Succeed with byte-identical files and hashes |

## Server

| Case | Intended behaviour |
| --- | --- |
| SSH fails (wrong key, host down, key has a passphrase and no agent) | Fail with the SSH error and the host and user tried |
| OS is not Ubuntu or Debian | Fail before changing anything; list supported systems |
| SSH user is not root and has no sudo | Fail with the exact command that needed sudo |
| Docker already installed, with containers Olympus did not create | Leave them alone; manage only the `olympus` Compose project ([ADR 0015](../ADR.md#0015-use-one-docker-compose-project-as-the-runtime)) |
| Port already used by something else | Fail for that tool in `plan`; name the port and the process using it. Ports published by the current `olympus` generation are ignored. |
| Server has less RAM than a recipe's `min_ram` | Warn in `plan`; `apply` continues only after its confirmation prompt shows the warning |
| ARM server and an image with no ARM build | Fail for that tool; name the image, the architecture and the platforms the lock recorded |
| `stack.lock` has no image platforms (written before the field existed) | Warn in `plan` and suggest `olym update`; do not guess compatibility. `update` fills platforms for digest-pinned references by fetching and verifying their index ([ADR 0061](../ADR.md#0061-resolve-platforms-for-digest-pinned-images-on-update)) |
| Server has less than 5 GiB free disk | Warn in `plan`; below 1 GiB fail and report the free space and path |
| Built tool and init service share a local tag | Skip both during pull, build once before up; reuse the image on rollback |
| Build fails before up | Restore the previous generation or take down the first failed deployment; suppress build output |
| Catalog ref changes while a lock exists | Keep the locked commit until update; reject a changed source URL |
| Disk full during image pull or build | Restore the previous generation (or take down a first apply), leave `current` unchanged, say that the server has no space left and how to free some; exit 3. The next `plan` reports the free space |

## During apply

| Case | Intended behaviour |
| --- | --- |
| One tool fails to start, or its health check never passes | Re-activate the previous generation; report the failed tool and its last log lines; exit non-zero |
| Writable config changes with a secret rotation | Complete the selected tool's init before it starts. On failed health, complete the previous generation's init before restarting the restored tool |
| A recipe runs as a non-root user | Mounted non-secret tool files are readable and new managed copies belong to the effective container user. The host-side store remains root-only |
| A tool with a managed-copy init service declares runtime security options | Init inherits the main service's no-new-privileges and seccomp settings |
| A managed file cannot be copied into its tool volume | Init fails immediately and Compose blocks the dependent tool. Activation restores the previous generation on update |
| A post-install hook fails or times out | Re-activate the previous generation or take the project down on first apply. A later forward apply can retry the failed hook |
| A tool with a completed hook is removed, re-added, or rolled back to | Keep the completion marker by tool name. The hook stays complete until `destroy --delete-data` clears it |
| Connection drops during upload | Nothing activated; `current` unchanged; re-running `apply` re-uploads only missing store entries |
| Connection drops after activation starts | The activator keeps running; with no confirmation by `confirm_timeout` it re-activates the previous generation and releases the lock ([ADR 0017](../ADR.md#0017-activate-on-the-server-and-roll-back-unless-the-cli-confirms)) |
| The new generation breaks SSH access (for example a port or firewall change) | The CLI cannot reconnect to confirm, so the server rolls back by itself |
| Confirmation arrives after the timeout | `confirm` fails and says the server already rolled back; `apply` exits non-zero |
| `apply --yes` | Skips only the local y/N question; always reconnect and confirm so lost access still rolls back |
| Activator binary on the server is a different version | Upload the matching build before activating; never run a mismatched activator |
| Activator binary fails its checksum | Refuse to run it; re-upload |
| Another `apply`, `rollback` or `gc` is running | Fail with who holds the lock and since when |
| Someone edited a tool's config file in the server store | `plan` reports drift; `apply` refuses to overwrite the store entry because running containers may mount it. It asks the operator to restore or remove the entry before retrying ([ADR 0063](../ADR.md#0063-harden-generation-and-activation-from-the-pre-v1-review)) |
| The detached activator dies before confirmation, or an unconfirmed journal is past its deadline | `status` and `status --json` report the interruption even with no current generation. They do not recover it; the next server write that takes the lock reverts it if still unfinished |
| Interrupted publish after rollback or keep-data destroy | Preserve confirmed history, including links above the base. Remove only the journaled pending link if its target matches. Retry failed rollbacks with the same metadata. Keep every link for legacy journals. |
| First `apply` on a server (no generations yet) | A failure leaves no current generation; containers that started are removed, even when restoring the previous secret files also fails (then the project is taken down and the run reports exit 5) |
| Tool needs an interactive login (Claude Code, Codex) | If the recipe takes provider keys (secrets delivered as `*_API_KEY`) and the stack gives none, `plan` and `apply` warn, without blocking, that the tool will start logged out until someone logs in interactively ([ADR 0065](../ADR.md#0065-treat-api-key-secrets-as-the-provider-login)) |
| Telegram token valid but `allow` is empty | Fail; an open bot lets anyone run the agent |

## Generations

| Case | Intended behaviour |
| --- | --- |
| The current or target generation changes after the numbered rollback prompt | Compare both numbers under lock before starting Compose. Refuse the stale approval and ask the operator to rerun `olym rollback`. |
| Previous OpenCode config lacks a verified nonblank `$schema` string | Refuse manual rollback before Compose. Advise a corrected apply and rotation of any exposed tokens. |
| `rollback` with no previous generation | Fail; say there is nothing to roll back to |
| `rollback` to a generation whose store entries `gc` deleted | Fail before changing anything; name every missing store entry and its tool; suggest re-applying the `stack.yaml` and `stack.lock` that produced that generation |
| The activator returns malformed or log-contaminated GC output | Fail in both human and JSON modes. Keep stdout empty and omit the response from the diagnostic. |
| `gc` | Never deletes entries used by `current` or the previous kept generations; reports space freed |
| Two runs render the same stack | Byte-identical generation and hashes (test for purity) |
| Only a secret value changed in `.env` | Hash unchanged; `plan` reports a secret change for that tool and `apply` restarts only it; a failed revert recreates the previous generation's tools whose values it restored |
| Restoring the previous secret values fails during a revert | Take the project down including containers declared only in the previous generation, retain volumes, record `rollback_failed`, report that the server may be down, exit 5; never claim a rollback |

## Destroy

| Case | Intended behaviour |
| --- | --- |
| No current generation, including after keep-data destroy, or unreadable manifest | Remove project-labelled containers and networks before deleting any requested data. A fresh host without Docker needs no Docker cleanup. |
| Containers removed by hand already | Skip them; remove what is left |
| Data volumes exist | Keep them unless `--delete-data` is passed; list the names of the kept project volumes, sorted. If Docker cannot list them, the destroy still succeeds and says so |

## Saved plans and competing runs

| Case | Intended behaviour |
| --- | --- |
| Desired generation, current id, SSH target or secret fingerprints changed after saving a plan | Refuse before server preparation; ask the operator to run plan again |
| Current changes after approval, or a secret rotation leaves the manifest ID unchanged after saved-plan validation | Recheck current and the saved plan’s server fingerprints under lock. Refuse before installing secrets or running Compose. |
| Concurrent apply uploads secrets | Unique root-only payload per request; a contender cannot replace another payload or confirm another request |
| Secret installation fails after earlier tools were replaced | Restore earlier tools and fingerprints before returning; return exit 5 if restoration itself fails |
| Confirmation arrives at or after its deadline | Refuse it; never extend the deadline |
