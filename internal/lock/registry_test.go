package lock

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const indexBody = `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","size":123,"platform":{"architecture":"amd64","os":"linux"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","size":124,"platform":{"architecture":"arm64","os":"linux"}},{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","size":125,"platform":{"architecture":"unknown","os":"unknown"}}]}`

func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func hostOf(t *testing.T, raw string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

func TestResolveImageDigest(t *testing.T) {
	var accept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/acme/tool/manifests/1.2" {
			http.NotFound(w, r)
			return
		}
		accept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", ociIndex)
		w.Header().Set("Docker-Content-Digest", digestOf(indexBody))
		w.Write([]byte(indexBody))
	}))
	defer srv.Close()

	host := hostOf(t, srv.URL)
	r := Resolver{Scheme: "http"}
	got, platforms, err := r.Resolve(context.Background(), host+"/acme/tool:1.2")
	if err != nil {
		t.Fatal(err)
	}
	want := host + "/acme/tool@" + digestOf(indexBody)
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if strings.Join(platforms, ",") != "linux/amd64,linux/arm64" {
		t.Fatalf("platforms = %v, want linux/amd64 and linux/arm64 without attestations", platforms)
	}
	if !strings.Contains(accept, ociIndex) {
		t.Fatalf("Accept header %q does not ask for an OCI index", accept)
	}
}

func TestResolveImageUsesBearerToken(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if r.URL.Query().Get("service") != "registry.test" {
				t.Errorf("token service = %q", r.URL.Query().Get("service"))
			}
			if r.URL.Query().Get("scope") != "repository:acme/tool:pull" {
				t.Errorf("token scope = %q", r.URL.Query().Get("scope"))
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"token":"test-token"}`))
		case "/v2/acme/tool/manifests/latest":
			if r.Header.Get("Authorization") != "Bearer test-token" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="`+srv.URL+`/token",service="registry.test",scope="repository:acme/tool:pull"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", dockerList)
			w.Write([]byte(`{"schemaVersion":2,"mediaType":"` + dockerList + `","manifests":[{"digest":"sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	host := hostOf(t, srv.URL)
	r := Resolver{Scheme: "http"}
	got, _, err := r.Resolve(context.Background(), host+"/acme/tool")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got, host+"/acme/tool@sha256:") {
		t.Fatalf("unexpected result %s", got)
	}
}

func TestResolveImageRejectsSingleManifest(t *testing.T) {
	const single = `{"schemaVersion":2,"mediaType":"application/vnd.docker.distribution.manifest.v2+json","layers":[]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.docker.distribution.manifest.v2+json")
		w.Write([]byte(single))
	}))
	defer srv.Close()

	r := Resolver{Scheme: "http"}
	_, _, err := r.Resolve(context.Background(), hostOf(t, srv.URL)+"/acme/tool:1.2")
	if err == nil || !strings.Contains(err.Error(), "not a multi-arch index") {
		t.Fatalf("got error %v, want a multi-arch rejection", err)
	}
}

func TestResolveImageRejectsBadDigestHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ociIndex)
		w.Header().Set("Docker-Content-Digest", "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc")
		w.Write([]byte(indexBody))
	}))
	defer srv.Close()

	r := Resolver{Scheme: "http"}
	_, _, err := r.Resolve(context.Background(), hostOf(t, srv.URL)+"/acme/tool:1.2")
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("got error %v, want a digest mismatch", err)
	}
}

func TestResolvePinnedImageReadsIndex(t *testing.T) {
	digest := digestOf(indexBody)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/acme/tool/manifests/"+digest {
			t.Errorf("request path = %q, want the pinned digest", r.URL.Path)
		}
		w.Header().Set("Content-Type", ociIndex)
		w.Header().Set("Docker-Content-Digest", digest)
		w.Write([]byte(indexBody))
	}))
	defer srv.Close()

	pinned := hostOf(t, srv.URL) + "/acme/tool@" + digest
	got, platforms, err := (Resolver{Scheme: "http"}).Resolve(context.Background(), pinned)
	if err != nil {
		t.Fatal(err)
	}
	if got != pinned {
		t.Fatalf("got %s, want %s", got, pinned)
	}
	if strings.Join(platforms, ",") != "linux/amd64,linux/arm64" {
		t.Fatalf("platforms = %v, want the pinned index platforms", platforms)
	}
}

func TestResolvePinnedImageRejectsMismatchedDigest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", ociIndex)
		w.Header().Set("Docker-Content-Digest", digestOf(indexBody))
		w.Write([]byte(indexBody))
	}))
	defer srv.Close()

	pinned := hostOf(t, srv.URL) + "/acme/tool@sha256:" + strings.Repeat("d", 64)
	_, _, err := (Resolver{Scheme: "http"}).Resolve(context.Background(), pinned)
	if err == nil || !strings.Contains(err.Error(), "does not match pinned digest") {
		t.Fatalf("got error %v, want a pinned digest mismatch", err)
	}
}

func TestSplitRegistry(t *testing.T) {
	cases := []struct {
		name, registry, repo string
	}{
		{"alpine", "registry-1.docker.io", "library/alpine"},
		{"nousresearch/hermes-agent", "registry-1.docker.io", "nousresearch/hermes-agent"},
		{"docker.io/library/alpine", "registry-1.docker.io", "library/alpine"},
		{"docker.io/node", "registry-1.docker.io", "library/node"},
		{"index.docker.io/node", "registry-1.docker.io", "library/node"},
		{"docker.io/acme/node", "registry-1.docker.io", "acme/node"},
		{"ghcr.io/acme/tool", "ghcr.io", "acme/tool"},
		{"localhost:5000/tool", "localhost:5000", "tool"},
	}
	for _, tc := range cases {
		registry, repo := splitRegistry(tc.name)
		if registry != tc.registry || repo != tc.repo {
			t.Errorf("%q: got %s/%s, want %s/%s", tc.name, registry, repo, tc.registry, tc.repo)
		}
	}
}

func TestDockerHubShortNameWithTag(t *testing.T) {
	name, tag, err := splitTag("docker.io/node:22-bookworm-slim")
	if err != nil {
		t.Fatal(err)
	}
	registry, repo := splitRegistry(name)
	if registry != "registry-1.docker.io" || repo != "library/node" || tag != "22-bookworm-slim" {
		t.Fatalf("got %s/%s:%s, want registry-1.docker.io/library/node:22-bookworm-slim", registry, repo, tag)
	}
}

func TestParseChallengeQuotedCommasAndEscapes(t *testing.T) {
	tests := []struct {
		name, challenge, scope, realm string
	}{
		{"scope comma", `realm="https://auth.example/token",service="registry",scope="repository:foo:pull,push"`, "repository:foo:pull,push", "https://auth.example/token"},
		{"escaped quote", `realm="https://auth.example/\"token",scope="repository:foo:pull,push"`, "repository:foo:pull,push", `https://auth.example/"token`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			params := parseChallenge(tt.challenge)
			if params["scope"] != tt.scope || params["realm"] != tt.realm {
				t.Fatalf("got realm %q and scope %q, want %q and %q", params["realm"], params["scope"], tt.realm, tt.scope)
			}
		})
	}
}

func TestResolverBlocksPrivateTokenRealmByResolvedAddress(t *testing.T) {
	r := Resolver{}
	_, err := r.token(context.Background(), `Bearer realm="https://localhost:1/token"`, "203.0.113.1", "acme/tool")
	if err == nil || !strings.Contains(err.Error(), "non-public address is blocked") {
		t.Fatalf("got error %v, want private resolved address rejection", err)
	}
}

func TestClientRedirectGuard(t *testing.T) {
	client, err := (Resolver{}).client(context.Background(), "203.0.113.1")
	if err != nil {
		t.Fatal(err)
	}
	via := []*http.Request{{URL: &url.URL{Scheme: "https", Host: "registry.example"}}}
	private := &http.Request{URL: &url.URL{Scheme: "https", Host: "127.0.0.1"}, Header: make(http.Header)}
	if err := client.CheckRedirect(private, via); err == nil {
		t.Fatal("private redirect was allowed")
	}
	public := &http.Request{URL: &url.URL{Scheme: "https", Host: "auth.example"}, Header: http.Header{"Authorization": []string{"Bearer secret"}}}
	if err := client.CheckRedirect(public, via); err != nil {
		t.Fatal(err)
	}
	if public.Header.Get("Authorization") != "" {
		t.Fatal("authorization header survived a cross-host redirect")
	}
}

func TestUnsafeRegistryIP(t *testing.T) {
	tests := []struct {
		name string
		ip   net.IP
		want bool
	}{
		{"loopback", net.ParseIP("127.0.0.1"), true},
		{"private", net.ParseIP("10.0.0.1"), true},
		{"link local", net.ParseIP("169.254.1.1"), true},
		{"unspecified", net.ParseIP("0.0.0.0"), true},
		{"multicast", net.ParseIP("224.0.0.1"), true},
		{"carrier grade NAT", net.ParseIP("100.64.0.1"), true},
		{"public", net.ParseIP("1.1.1.1"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := unsafeRegistryIP(tt.ip); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveAll(t *testing.T) {
	const body = `{"manifests":[{"platform":{"os":"linux","architecture":"amd64"}}]}`
	for _, tc := range []struct {
		name    string
		names   []string
		missing string
		wantErr string
		want    int // distinct images resolved
	}{
		{name: "none"},
		{name: "shared image", names: []string{"node", "node", "node"}, want: 1},
		{name: "more than the limit", names: []string{"h", "a", "g", "b", "f", "c", "e", "d", "a"}, want: 8},
		{name: "first failure in order wins", names: []string{"f", "e", "d", "c", "b", "a"}, missing: "bde", wantErr: "/b/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			requests := map[string]int{}
			active, peak := 0, 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				name := strings.Split(r.URL.Path, "/")[2]
				mu.Lock()
				requests[name]++
				active++
				peak = max(peak, active)
				mu.Unlock()
				time.Sleep(5 * time.Millisecond)
				mu.Lock()
				active--
				mu.Unlock()
				if tc.missing != "" && strings.Contains(tc.missing, name) {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", ociIndex)
				fmt.Fprint(w, body)
			}))
			defer server.Close()
			host := hostOf(t, server.URL)
			var refs []string
			for _, name := range tc.names {
				refs = append(refs, host+"/"+name+":1")
			}
			images, err := (Resolver{Scheme: "http"}).ResolveAll(t.Context(), refs)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got error %v, want one naming %q", err, tc.wantErr)
				}
				return
			}
			if err != nil || len(images) != tc.want {
				t.Fatalf("got %d images, error %v; want %d", len(images), err, tc.want)
			}
			for i, ref := range refs {
				want := host + "/" + tc.names[i] + "@" + digestOf(body)
				if got := images[ref]; got.Pinned != want || !slices.Equal(got.Platforms, []string{"linux/amd64"}) {
					t.Errorf("%s resolved to %+v, want %s", ref, got, want)
				}
			}
			for name, n := range requests {
				if n != 1 {
					t.Errorf("image %s was requested %d times, want 1", name, n)
				}
			}
			if peak > maxResolves || tc.want > maxResolves && peak < 2 {
				t.Errorf("peak concurrency was %d, want 2 to %d", peak, maxResolves)
			}
		})
	}
}
