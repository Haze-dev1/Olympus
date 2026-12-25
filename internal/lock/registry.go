package lock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	ociIndex   = "application/vnd.oci.image.index.v1+json"
	dockerList = "application/vnd.docker.distribution.manifest.list.v2+json"

	maxManifest = 8 << 20
	maxToken    = 1 << 20
)

var (
	digestRE   = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	repoNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*$`)
	tagRE      = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
	acceptAll  = strings.Join([]string{
		ociIndex,
		dockerList,
		"application/vnd.oci.image.manifest.v1+json",
		"application/vnd.docker.distribution.manifest.v2+json",
	}, ", ")
)

// Resolver resolves image references through a registry. Its zero value is
// usable: it uses the default HTTP client and HTTPS. Scheme exists so tests can
// point at an HTTP test server.
type Resolver struct {
	Client *http.Client
	Scheme string
}

// Resolve turns "repo/name:tag" into "repo/name@sha256:<index digest>" and
// reports the "os/architecture" pairs the index covers. A reference already
// pinned by sha256 digest keeps that digest but still fetches its index, so
// update can record platforms. Only multi-architecture indexes and manifest
// lists are accepted, because the lock must work on both amd64 and arm64.
func (r Resolver) Resolve(ctx context.Context, ref string) (string, []string, error) {
	ref = strings.TrimSpace(ref)
	if name, digest, ok := strings.Cut(ref, "@"); ok {
		if _, _, err := splitTag(name); err != nil || !digestRE.MatchString(digest) {
			return "", nil, fmt.Errorf("lock: invalid image reference %q", ref)
		}
		_, platforms, err := r.index(ctx, ref, name, digest)
		if err != nil {
			return "", nil, err
		}
		return name + "@" + digest, platforms, nil
	}

	name, tag, err := splitTag(ref)
	if err != nil {
		return "", nil, err
	}
	digest, platforms, err := r.index(ctx, ref, name, tag)
	if err != nil {
		return "", nil, err
	}
	return name + "@" + digest, platforms, nil
}

// maxResolves bounds concurrent registry lookups.
const maxResolves = 4

// Image is one resolved reference: the digest-pinned image and the
// "os/architecture" pairs its index covers.
type Image struct {
	Pinned    string
	Platforms []string
}

// ResolveAll resolves each distinct reference once, a few at a time. When
// several fail it always reports the first in sorted order: lookups start in
// that order, and a failure only stops later ones from starting.
func (r Resolver) ResolveAll(ctx context.Context, refs []string) (map[string]Image, error) {
	refs = slices.Compact(slices.Sorted(slices.Values(refs)))
	images := make([]Image, len(refs))
	errs := make([]error, len(refs))
	var next atomic.Int64
	var failed atomic.Bool
	var wg sync.WaitGroup
	for range min(maxResolves, len(refs)) {
		wg.Go(func() {
			for !failed.Load() {
				i := int(next.Add(1)) - 1
				if i >= len(refs) {
					return
				}
				images[i].Pinned, images[i].Platforms, errs[i] = r.Resolve(ctx, refs[i])
				if errs[i] != nil {
					failed.Store(true)
				}
			}
		})
	}
	wg.Wait()
	resolved := make(map[string]Image, len(refs))
	for i, ref := range refs {
		if errs[i] != nil {
			return nil, errs[i]
		}
		resolved[ref] = images[i]
	}
	return resolved, nil
}

// index fetches the manifest named by version (a tag or a pinned digest) and
// returns its digest and platforms. A pinned digest must match the bytes the
// registry serves.
func (r Resolver) index(ctx context.Context, ref, name, version string) (string, []string, error) {
	registry, repo := splitRegistry(name)
	scheme := r.Scheme
	if scheme == "" {
		scheme = "https"
	}
	endpoint := (&url.URL{
		Scheme: scheme,
		Host:   registry,
		Path:   "/v2/" + repo + "/manifests/" + version,
	}).String()

	body, mediaType, err := r.manifest(ctx, endpoint, repo, registry)
	if err != nil {
		return "", nil, err
	}
	if mediaType != ociIndex && mediaType != dockerList {
		return "", nil, fmt.Errorf("lock: %s is not a multi-arch index (media type %q)", ref, mediaType)
	}
	sum := sha256.Sum256(body)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if strings.HasPrefix(version, "sha256:") && digest != version {
		return "", nil, fmt.Errorf("lock: %s: registry manifest does not match pinned digest %s", ref, version)
	}
	var index struct {
		Manifests []struct {
			Platform *struct {
				OS           string `json:"os"`
				Architecture string `json:"architecture"`
			} `json:"platform"`
		} `json:"manifests"`
	}
	if err := json.Unmarshal(body, &index); err != nil || len(index.Manifests) == 0 {
		return "", nil, fmt.Errorf("lock: %s: response is not a valid image index", ref)
	}
	seen := map[string]bool{}
	var platforms []string
	for _, m := range index.Manifests {
		if m.Platform == nil || m.Platform.OS == "" || m.Platform.OS == "unknown" || m.Platform.Architecture == "" || m.Platform.Architecture == "unknown" {
			continue
		}
		p := m.Platform.OS + "/" + m.Platform.Architecture
		if validPlatform(p) && !seen[p] {
			seen[p] = true
			platforms = append(platforms, p)
		}
	}
	sort.Strings(platforms)
	return digest, platforms, nil
}

func splitTag(ref string) (name, tag string, err error) {
	name, tag = ref, "latest"
	if i := strings.LastIndex(ref, ":"); i > strings.LastIndex(ref, "/") {
		name, tag = ref[:i], ref[i+1:]
	}
	if !validRepoName(name) || !tagRE.MatchString(tag) {
		return "", "", fmt.Errorf("lock: invalid image reference %q", ref)
	}
	return name, tag, nil
}

func validRepoName(name string) bool {
	if !repoNameRE.MatchString(name) {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// splitRegistry returns the API host and repository path. Docker Hub short
// names get the library/ prefix.
func splitRegistry(name string) (registry, repo string) {
	if i := strings.Index(name, "/"); i > 0 {
		first := name[:i]
		if strings.ContainsAny(first, ".:") || first == "localhost" {
			if first == "docker.io" || first == "index.docker.io" {
				repo := name[i+1:]
				if !strings.Contains(repo, "/") {
					repo = "library/" + repo
				}
				return "registry-1.docker.io", repo
			}
			return first, name[i+1:]
		}
		return "registry-1.docker.io", name
	}
	return "registry-1.docker.io", "library/" + name
}

func (r Resolver) manifest(ctx context.Context, endpoint, repo, registry string) ([]byte, string, error) {
	resp, err := r.get(ctx, endpoint, "", registry)
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode == http.StatusUnauthorized {
		challenge := resp.Header.Get("WWW-Authenticate")
		resp.Body.Close()
		token, err := r.token(ctx, challenge, resp.Request.URL.Host, repo)
		if err != nil {
			return nil, "", err
		}
		resp, err = r.get(ctx, endpoint, token, registry)
		if err != nil {
			return nil, "", err
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("lock: registry returned %s for %s", resp.Status, endpoint)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifest+1))
	if err != nil {
		return nil, "", fmt.Errorf("lock: read manifest: %w", err)
	}
	if len(body) > maxManifest {
		return nil, "", fmt.Errorf("lock: manifest for %s exceeds %d bytes", repo, maxManifest)
	}
	sum := sha256.Sum256(body)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	if got := resp.Header.Get("Docker-Content-Digest"); got != "" && got != digest {
		return nil, "", fmt.Errorf("lock: registry digest %s does not match the manifest (%s)", got, digest)
	}
	mediaType := resp.Header.Get("Content-Type")
	if i := strings.IndexByte(mediaType, ';'); i >= 0 {
		mediaType = mediaType[:i]
	}
	return body, strings.TrimSpace(mediaType), nil
}

func (r Resolver) token(ctx context.Context, challenge, registry, repo string) (string, error) {
	if !strings.HasPrefix(challenge, "Bearer ") {
		return "", fmt.Errorf("lock: registry requires authentication (%s)", challenge)
	}
	params := parseChallenge(strings.TrimPrefix(challenge, "Bearer "))
	realm := params["realm"]
	if realm == "" {
		return "", fmt.Errorf("lock: registry auth challenge has no realm")
	}
	u, err := url.Parse(realm)
	// The registry chooses this URL and the request leaves the operator's
	// machine: require TLS, and no local address unless it is the registry's own.
	invalidScheme := u != nil && u.Scheme != "https" && (u.Scheme != "http" || r.Scheme != "http")
	if err != nil || invalidScheme || u.Hostname() == "" {
		return "", fmt.Errorf("lock: invalid registry auth realm %q", realm)
	}
	if r.Scheme != "http" && localHost(u.Hostname()) && !strings.EqualFold(u.Hostname(), registryHost(registry)) {
		return "", fmt.Errorf("lock: registry auth realm points to a local address")
	}
	q := u.Query()
	if service := params["service"]; service != "" {
		q.Set("service", service)
	}
	scope := params["scope"]
	if scope == "" {
		scope = "repository:" + repo + ":pull"
	}
	q.Set("scope", scope)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("lock: build token request: %w", err)
	}
	client, err := r.client(ctx, registry)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("lock: fetch registry token: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("lock: token endpoint returned %s", resp.Status)
	}
	var tok struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxToken)).Decode(&tok); err != nil {
		return "", fmt.Errorf("lock: parse registry token: %w", err)
	}
	if tok.Token != "" {
		return tok.Token, nil
	}
	if tok.AccessToken != "" {
		return tok.AccessToken, nil
	}
	return "", fmt.Errorf("lock: token endpoint returned no token")
}

func parseChallenge(s string) map[string]string {
	params := map[string]string{}
	quoted, escaped, start := false, false, 0
	for i := 0; i <= len(s); i++ {
		if i < len(s) {
			if escaped {
				escaped = false
				continue
			}
			if quoted && s[i] == '\\' {
				escaped = true
				continue
			}
			if s[i] == '"' {
				quoted = !quoted
				continue
			}
			if s[i] != ',' || quoted {
				continue
			}
		}
		part := s[start:i]
		start = i + 1
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			if unquoted, err := strconv.Unquote(value); err == nil {
				value = unquoted
			}
		}
		params[strings.ToLower(strings.TrimSpace(key))] = strings.Trim(value, `"`)
	}
	return params
}

func (r Resolver) get(ctx context.Context, endpoint, token, registry string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("lock: build manifest request: %w", err)
	}
	req.Header.Set("Accept", acceptAll)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	client, err := r.client(ctx, registry)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("lock: fetch manifest: %w", err)
	}
	return resp, nil
}

func (r Resolver) client(ctx context.Context, registry string) (*http.Client, error) {
	base := r.Client
	if base == nil {
		base = &http.Client{Timeout: 30 * time.Second}
	}
	client := *base
	transport, ok := base.Transport.(*http.Transport)
	if base.Transport == nil {
		transport, ok = http.DefaultTransport.(*http.Transport)
	}
	if !ok {
		if r.Scheme != "http" {
			return nil, fmt.Errorf("lock: registry client transport cannot enforce address checks")
		}
	} else {
		transport = transport.Clone()
		if r.Scheme != "http" {
			transport.Proxy = nil
			transport.DialTLSContext = nil
			allowed := map[string]bool{}
			if host := registryHost(registry); host != "" {
				ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
				if err == nil {
					for _, ip := range ips {
						allowed[ip.String()] = true
					}
				}
			}
			transport.DialContext = (&net.Dialer{
				Timeout:   30 * time.Second,
				KeepAlive: 30 * time.Second,
				Control: func(_, address string, _ syscall.RawConn) error {
					host, _, err := net.SplitHostPort(address)
					if err != nil {
						return err
					}
					ip := net.ParseIP(host)
					if ip == nil || unsafeRegistryIP(ip) && !allowed[ip.String()] {
						return fmt.Errorf("lock: registry connection to a non-public address is blocked")
					}
					return nil
				},
			}).DialContext
		}
		client.Transport = transport
	}
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > 0 && !strings.EqualFold(req.URL.Host, via[0].URL.Host) {
			req.Header.Del("Authorization")
		}
		if r.Scheme != "http" && (req.URL.Scheme != "https" || localHost(req.URL.Hostname()) && !strings.EqualFold(req.URL.Hostname(), registryHost(registry))) {
			return fmt.Errorf("lock: registry redirect to a local or insecure address is blocked")
		}
		if len(via) > 10 {
			return errors.New("lock: refused registry redirect")
		}
		return nil
	}
	return &client, nil
}

func registryHost(registry string) string {
	if host, _, err := net.SplitHostPort(registry); err == nil {
		return strings.Trim(host, "[]")
	}
	return strings.Trim(registry, "[]")
}

func localHost(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && unsafeRegistryIP(ip)
}

func unsafeRegistryIP(ip net.IP) bool {
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xc0 == 64 {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}
