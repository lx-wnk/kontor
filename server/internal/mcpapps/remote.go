package mcpapps

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MaskedHeader stands for a header value written out in a definition, which the
// API does not return: a server registered with Claude Code often carries its token there.
const MaskedHeader = "••••••"

var (
	// secretRef is Claude Code's own ${NAME} form, so an exported definition works there too.
	secretRef  = regexp.MustCompile(`\$\{([A-Z_][A-Z0-9_]*)\}`)
	headerName = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

	errSignIn = errors.New("the server refused the credentials (401); check the header and its secret, a sign-in in the browser (OAuth) is not supported")
)

// IsRemote reports whether the server is reached over HTTP instead of started.
func (e ServerEntry) IsRemote() bool {
	return e.Type == "http" || e.Type == "streamable-http" || e.Type == "sse"
}

// CheckRemote says what is wrong with the address or a header name.
func (e ServerEntry) CheckRemote() error {
	if e.Command != "" {
		return errors.New("a server has either a command or a url")
	}
	u, err := url.Parse(e.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("url must be an http or https address")
	}
	if u.User != nil {
		return errors.New("url must not contain credentials; use a header")
	}
	for name := range e.Headers {
		if !headerName.MatchString(name) {
			return fmt.Errorf("headers: %q is not a header name", name)
		}
	}
	return nil
}

// HeaderSecrets lists the secrets the headers ask for as ${NAME}, sorted.
func (e ServerEntry) HeaderSecrets() []string {
	var names []string
	for _, value := range e.Headers {
		for _, m := range secretRef.FindAllStringSubmatch(value, -1) {
			names = append(names, m[1])
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// MaskHeaders hides every header value that does not name a secret.
func (e ServerEntry) MaskHeaders() ServerEntry {
	e.Headers = maps.Clone(e.Headers)
	for name, value := range e.Headers {
		if !secretRef.MatchString(value) {
			e.Headers[name] = MaskedHeader
		}
	}
	return e
}

// UnmaskHeaders puts the stored value back where a client sent the mask.
func (e ServerEntry) UnmaskHeaders(stored ServerEntry) (ServerEntry, error) {
	e.Headers = maps.Clone(e.Headers)
	for name, value := range e.Headers {
		if value != MaskedHeader {
			continue
		}
		old, ok := stored.Headers[name]
		if !ok {
			return e, fmt.Errorf("headers: %s needs a value", name)
		}
		e.Headers[name] = old
	}
	return e, nil
}

// expandHeaders fills in the secrets. A ${NAME} without one stays as it is.
func expandHeaders(headers, secrets map[string]string) map[string]string {
	out := make(map[string]string, len(headers))
	for name, value := range headers {
		out[name] = secretRef.ReplaceAllStringFunc(value, func(ref string) string {
			if secret, ok := secrets[ref[2:len(ref)-1]]; ok {
				return secret
			}
			return ref
		})
	}
	return out
}

func withHeaderSecrets(raw json.RawMessage, entry ServerEntry, secrets map[string]string) (json.RawMessage, error) {
	if len(entry.HeaderSecrets()) == 0 {
		return raw, nil
	}
	entry.Headers = expandHeaders(entry.Headers, secrets)
	return MergeEntry(raw, entry)
}

func remoteTransport(entry ServerEntry, secrets map[string]string) (mcp.Transport, error) {
	if err := entry.CheckRemote(); err != nil {
		return nil, err
	}
	if strings.Contains(entry.URL, "${") {
		return nil, errors.New("url contains a ${…} placeholder; Kontor fills them in for headers only")
	}
	for name, value := range entry.Headers {
		for _, m := range secretRef.FindAllStringSubmatch(value, -1) {
			if _, ok := secrets[m[1]]; !ok {
				return nil, fmt.Errorf("header %s needs the secret %s, which is not set", name, m[1])
			}
		}
	}
	endpoint, err := url.Parse(entry.URL)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: headerTransport{origin: originOf(endpoint), headers: expandHeaders(entry.Headers, secrets)}}
	if entry.Type == "sse" {
		return &mcp.SSEClientTransport{Endpoint: entry.URL, HTTPClient: client}, nil
	}
	return &mcp.StreamableClientTransport{Endpoint: entry.URL, HTTPClient: client, DisableStandaloneSSE: true}, nil
}

// headerTransport adds the headers to requests for the server's own origin only:
// a redirect, or the message address an sse server names, may point elsewhere.
type headerTransport struct {
	origin  string
	headers map[string]string
}

func originOf(u *url.URL) string { return u.Scheme + "://" + u.Host }

func (t headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if originOf(req.URL) == t.origin {
		req = req.Clone(req.Context())
		for name, value := range t.headers {
			req.Header.Set(name, value)
		}
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err == nil && resp.StatusCode == http.StatusUnauthorized {
		_ = resp.Body.Close()
		return nil, errSignIn
	}
	return resp, err
}
