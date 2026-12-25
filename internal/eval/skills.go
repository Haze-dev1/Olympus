package eval

import (
	"fmt"
	"strings"

	"github.com/Haze-dev1/Olympus/internal/recipe"
)

const skillLedger = ".olympus-managed-files"

// checkPathScript refuses a destination outside the tool volume or one that is,
// or passes through, a symlink inside the volume root. OS-owned ancestors above
// the volume mount point (for example /var/run -> /run or macOS /var -> /private/var)
// are not inspected.
const checkPathScript = `check_path() {
 base="$1"
 target="$2"
 case "$base" in /*) ;; *) exit 1;; esac
 case "$base" in */) exit 1;; esac
 case "$target" in "$base"/*) ;; *) exit 1;; esac
 case "$target" in */) exit 1;; esac
 rest=${target#"$base"/}
 current="$base"
 while [ -n "$rest" ]; do
  part=${rest%%/*}
  if [ "$part" = "$rest" ]; then rest=''; else rest=${rest#*/}; fi
  [ -n "$part" ] || exit 1
  case "$part" in .|..) exit 1;; esac
  current="$current/$part"
  [ ! -L "$current" ] || exit 1
 done
}
`

// atomicCopyScript writes a managed file or copied skill to a sibling temp
// file in the same directory and replaces the target with mv -f, so a running
// container never sees a half-written file during an upgrade.
const atomicCopyScript = `atomic_copy() {
 vol="$1"
 src="$2"
 dst="$3"
 check_path "$vol" "$dst"
 dir=${dst%/*}
 base=${dst##*/}
 tmp="$dir/.olympus-tmp-$base"
 check_path "$vol" "$tmp"
 [ ! -d "$dst" ] || exit 1
 [ ! -d "$tmp" ] || exit 1
 mkdir -p "$dir"
 if cp "$src" "$tmp" && mv -f "$tmp" "$dst"; then
  return 0
 fi
 rm -f -- "$tmp"
 exit 1
}
`

// pruneSkills removes only files recorded by a previous init. It deliberately
// leaves directories and unrecorded files alone, including agent-created skills.
func pruneSkills(volRoot, dir string) (string, error) {
	if !recipe.ShellSafe(volRoot) {
		return "", fmt.Errorf("skill volume root is not shell-safe")
	}
	if !recipe.ShellSafe(dir) {
		return "", fmt.Errorf("skill directory is not shell-safe")
	}
	if !strings.HasPrefix(dir, volRoot+"/") {
		return "", fmt.Errorf("skill directory is outside tool volume")
	}
	// The volume is writable by the tool. Validate the old ledger and every
	// ancestor inside the tool volume before deleting anything; a symlink must
	// never redirect pruning.
	return fmt.Sprintf(`vol='%s'
root='%s'
ledger="$root/%s"
check_path "$vol" "$ledger"
if [ -f "$ledger" ]; then
 while IFS= read -r rel || [ -n "$rel" ]; do
  case "$rel" in ''|/*|*[!A-Za-z0-9._@+/-]*|'%s') exit 1;; esac
  check_path "$vol" "$root/$rel"
 done < "$ledger"
 while IFS= read -r rel || [ -n "$rel" ]; do
  rm -f -- "$root/$rel"
 done < "$ledger"
fi
`, volRoot, dir, skillLedger, skillLedger), nil
}
