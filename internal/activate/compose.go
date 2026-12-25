package activate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/Haze-dev1/Olympus/internal/encode"
	"github.com/Haze-dev1/Olympus/internal/schema"
)

// Compose is the production Runner: docker compose scoped to the "olympus"
// project (A11), every command built as an argument list (A2). No secret value
// is ever passed on a command line (A1).
type Compose struct {
	Bin string    // docker by default
	Log io.Writer // optional sink for lifecycle stdout
}

var (
	_ Runner      = Compose{}
	_ imagePruner = Compose{}

	// builtImagePattern matches only locally built Olympus images (A11).
	builtImagePattern = regexp.MustCompile(`^olympus/[a-z][a-z0-9-]{0,30}:sha256-[0-9a-f]{12}$`)
)

// Pull pulls the generation's images.
func (c Compose) Pull(ctx context.Context, composeFile string) error {
	return c.run(ctx, composeFile, "pull", "--ignore-buildable")
}

// Build prepares missing content-addressed images. Keeping an existing image
// preserves its identity across no-op activation and rollback, including offline.
func (c Compose) Build(ctx context.Context, file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return errors.New("activate: cannot read Compose build configuration")
	}
	doc, err := encode.Unmarshal("yaml", data)
	if err != nil {
		return errors.New("activate: invalid Compose build configuration")
	}
	services, _ := doc["services"].(map[string]any)
	seen := map[string]bool{}
	var missing []string
	for _, name := range schema.Keys(services) {
		service, _ := services[name].(map[string]any)
		if service["build"] == nil {
			continue
		}
		image, _ := service["image"].(string)
		if seen[image] {
			continue
		}
		seen[image] = true
		//nolint:gosec // G204: image is parsed from compose service config, passed as separate argv argument (A2)
		if exec.CommandContext(ctx, c.bin(), "image", "inspect", image).Run() == nil {
			continue
		}
		missing = append(missing, name)
	}
	if len(missing) == 0 {
		return nil // without names, Compose would build every service
	}
	return c.run(ctx, file, append([]string{"build", "--build-arg", "SOURCE_DATE_EPOCH=0"}, missing...)...)
}

// Up starts the generation's services, removing containers no longer declared.
func (c Compose) Up(ctx context.Context, composeFile string) error {
	return c.run(ctx, composeFile, "up", "-d", "--no-build", "--pull", "never", "--remove-orphans")
}

// Recreate restarts the selected tools and lets Compose run their init
// dependencies first. Images are already pulled and built (A7). Removing
// orphans avoids port conflicts when replacing a tool alongside secret rotation.
func (c Compose) Recreate(ctx context.Context, file string, tools []string) error {
	return c.run(ctx, file, append([]string{"up", "-d", "--no-build", "--pull", "never", "--force-recreate", "--remove-orphans"}, tools...)...)
}

// PruneImages removes locally built Olympus images (olympus/<tool>:sha256-<12hex>)
// that are not in keep. External and non-Olympus images are never touched (A11).
func (c Compose) PruneImages(ctx context.Context, keep map[string]bool) ([]string, error) {
	//nolint:gosec // G204: fixed arguments scoped to olympus/* built image tags (A2, A11)
	out, err := exec.CommandContext(ctx, c.bin(), "images", "--format", "{{.Repository}}:{{.Tag}}", "--filter", "reference=olympus/*").Output()
	if err != nil {
		return nil, fmt.Errorf("activate: list built images: %w", err)
	}
	seen := map[string]bool{}
	var removed []string
	var removeErr error
	for ref := range strings.SplitSeq(string(out), "\n") {
		ref = strings.TrimSpace(ref)
		if !builtImagePattern.MatchString(ref) || keep[ref] || seen[ref] {
			continue
		}
		seen[ref] = true
		//nolint:gosec // G204: ref matches builtImagePattern and follows -- option terminator (A2, A11)
		if err := exec.CommandContext(ctx, c.bin(), "image", "rm", "--", ref).Run(); err != nil {
			removeErr = errors.Join(removeErr, fmt.Errorf("activate: remove image %s: %w", ref, err))
			continue
		}
		removed = append(removed, ref)
	}
	return removed, removeErr
}

// Down removes the project's containers, including orphans, and keeps volumes.
func (c Compose) Down(ctx context.Context, composeFile string) error {
	return c.run(ctx, composeFile, "down", "--remove-orphans")
}

// DownProject removes labelled containers and networks when no Compose file is readable (A11).
func (c Compose) DownProject(ctx context.Context) error {
	for _, kind := range []string{"container", "network"} {
		list := []string{kind, "ls", "--quiet", "--filter", "label=com.docker.compose.project=" + Project, "--no-trunc"}
		if kind == "container" {
			list = append(list, "--all")
		}
		//nolint:gosec // Fixed resource types and project label (A11).
		out, err := exec.CommandContext(ctx, c.bin(), list...).Output()
		if err != nil {
			return fmt.Errorf("destroy: list project %ss: %w", kind, err)
		}
		ids := strings.Fields(string(out))
		if len(ids) == 0 {
			continue
		}
		args := []string{kind, "rm"}
		if kind == "container" {
			args = append(args, "-f")
		}
		args = append(args, "--")
		//nolint:gosec // Only IDs from the project-filtered list, after --.
		if err := exec.CommandContext(ctx, c.bin(), append(args, ids...)...).Run(); err != nil {
			return fmt.Errorf("destroy: remove project %ss: %w", kind, err)
		}
	}
	return nil
}

// Exec runs a command inside one tool's container without capturing output (A1, A8).
func (c Compose) Exec(ctx context.Context, composeFile, tool string, args []string) error {
	argv := c.args(composeFile, append([]string{"exec", "-T", tool}, args...)...)
	return exec.CommandContext(ctx, argv[0], argv[1:]...).Run() //nolint:gosec // Scoped Compose argv, no shell.
}

// PostInstall runs recipe arguments in the tool container and discards output,
// which could contain values from the container's secret environment.
func (c Compose) PostInstall(ctx context.Context, file, tool string, args []string) error {
	argv := c.args(file, append([]string{"exec", "-T", "--interactive=false", "--", tool}, args...)...)
	return exec.CommandContext(ctx, argv[0], argv[1:]...).Run() //nolint:gosec // Recipe argv follows the option terminator and tool name in a scoped Compose exec.
}

func (c Compose) args(composeFile string, rest ...string) []string {
	return append([]string{c.bin(), "compose", "-p", Project, "-f", composeFile}, rest...)
}

func (c Compose) bin() string {
	if c.Bin == "" {
		return "docker"
	}
	return c.Bin
}

// noSpace is how Docker reports a full disk.
const noSpace = "no space left on device"

// run retains only known diagnostic phrases. Docker can echo credentials,
// build scripts and arbitrary registry responses even on the final line.
func (c Compose) run(ctx context.Context, file string, rest ...string) error {
	args := c.args(file, rest...)
	var tail tailBuffer
	//nolint:gosec // Lifecycle argv is constructed by c.args without a shell.
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Stdout = c.Log
	cmd.Stderr = &tail
	if err := cmd.Run(); err != nil {
		verb := rest[0]
		tailText := strings.ToLower(string(tail.buf))
		for _, reason := range []string{
			noSpace, "disk quota exceeded", "too many requests", "toomanyrequests",
			"rate limit", "429 too many requests", "pull access denied", "unauthorized", "manifest unknown", "no matching manifest",
			"address already in use", "port is already allocated", "connection refused", "i/o timeout",
			"context deadline exceeded", "permission denied", "cannot connect to the docker daemon",
			"failed to resolve source metadata", "failed to solve", "failed to build", "unhealthy",
		} {
			if strings.Contains(tailText, reason) {
				return fmt.Errorf("compose %s failed: %s: %w", verb, reason, err)
			}
		}
		return fmt.Errorf("compose %s failed: %w", verb, err)
	}
	return nil
}

// tailBuffer keeps the last 4 KiB of stderr until cmd.Run returns.
type tailBuffer struct{ buf []byte }

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > 4096 {
		t.buf = t.buf[len(t.buf)-4096:]
	}
	return len(p), nil
}

// Checker is the production HealthChecker: an HTTP GET from the host, so an
// image needs no curl, or a command inside the tool's container (TRD 8.5).
type Checker struct {
	Runner Runner
	Client *http.Client
}

// Check runs one health check once; the activator retries it.
func (c Checker) Check(ctx context.Context, composeFile, tool string, spec Health) error {
	switch {
	case spec.HTTP != nil:
		return c.checkHTTP(ctx, spec.HTTP)
	case len(spec.Command) > 0:
		if c.Runner == nil {
			return errors.New("activate: no Compose runner for the health command")
		}
		if err := c.Runner.Exec(ctx, composeFile, tool, spec.Command); err != nil {
			return fmt.Errorf("health command in %s: %w", tool, err)
		}
		return nil
	}
	return errors.New("activate: health check sets neither http nor command")
}

func (c Checker) checkHTTP(ctx context.Context, check *HTTPCheck) error {
	path := check.Path
	if path == "" {
		path = "/"
	}
	url := fmt.Sprintf("http://127.0.0.1:%d%s", check.Port, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("GET %s: %w", url, err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return nil
}

func (c Checker) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return defaultClient
}

// defaultClient bounds one attempt; the activator owns the overall timeout.
// It never follows a redirect or uses a proxy: only the declared loopback
// endpoint may answer for a tool.
var defaultClient = &http.Client{
	Timeout:       5 * time.Second,
	Transport:     &http.Transport{Proxy: nil},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}
