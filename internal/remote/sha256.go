package remote

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

// maxHashCommand bounds the quoted length of one sha256sum command. sshd hands
// the whole command to the login shell as a single argument, which Linux caps
// at 128 KiB, and RFC 4253 only guarantees 32 KiB SSH payloads.
const maxHashCommand = 30 << 10

var sha256RE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// SHA256Sums hashes server files with as few sha256sum commands as the command
// length allows and returns hex digests by path. run executes one argument list
// and must return its standard output even on error. A file sha256sum could not
// read is left out of the result; any other failure is an error.
func SHA256Sums(ctx context.Context, run func(context.Context, []string) ([]byte, error), paths []string) (map[string]string, error) {
	sums := make(map[string]string, len(paths))
	for len(paths) > 0 {
		n, size := 0, 0
		for n < len(paths) {
			size += len(quote(paths[n])) + 1
			if n > 0 && size > maxHashCommand {
				break
			}
			n++
		}
		chunk := paths[:n]
		paths = paths[n:]
		out, err := run(ctx, append([]string{"sha256sum", "--"}, chunk...))
		var exit interface{ ExitStatus() int }
		if err != nil && (!errors.As(err, &exit) || exit.ExitStatus() != 1) {
			return nil, err
		}
		reported := map[string]string{}
		for line := range strings.SplitSeq(string(out), "\n") {
			// A leading backslash marks a line whose file name is escaped.
			sum, name, ok := strings.Cut(strings.TrimPrefix(line, `\`), "  ")
			if ok && sha256RE.MatchString(sum) {
				reported[name] = sum
			}
		}
		for _, p := range chunk {
			sum, ok := reported[escapeName.Replace(p)]
			if ok {
				sums[p] = sum
			} else if err == nil {
				return nil, errors.New("remote: sha256sum reported no digest for a file")
			}
		}
	}
	return sums, nil
}

// escapeName writes a file name the way sha256sum prints it.
var escapeName = strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`)
