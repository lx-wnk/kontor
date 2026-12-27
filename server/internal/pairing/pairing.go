// Package pairing decides which browser may answer a permission prompt when no
// login is configured.
//
// Without a login every local process can call the API, so an agent could
// approve its own tool calls with curl. What an agent restricted to its project
// and the network does not have is a file in the user's home directory: the
// pairing secret. `kontor open` and the desktop app read it, mint a short-lived
// single-use code and hand it to the user's browser, which swaps it here for a
// key of its own.
//
// The secret never travels: codes are minted by whoever can read the file, not
// requested from the server, and the server re-reads the file on every check,
// so replacing or deleting it ends every pairing at once.
//
// Neither does the browser's key after that first answer. Another program can
// hold Kontor's port while Kontor is down, and an open page keeps talking to it,
// so the page only ever sends a proof: an HMAC with its key over the nonce of
// this server's run, the method and path, and the body with the request's id and
// the decision. Such a proof opens nothing else, nothing after a restart, and
// nothing twice, because a request is answered once.
package pairing

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// CodeTTL is how long a code from NewCode can be redeemed.
	CodeTTL = 60 * time.Second

	// FragmentKey names the code in the URL fragment, which browsers send
	// neither to the server nor in a Referer.
	FragmentKey = "pair"

	// ProofHeader carries "<pairing>.<proof>".
	ProofHeader = "X-Kontor-Pairing"

	pairingTTL = 365 * 24 * time.Hour
	// clockSlack allows for a container clock that runs slightly behind the host's.
	clockSlack = 5 * time.Second

	minSecretLen = 32
)

// secretFile is relative to the home directory, next to the hooks secret.
// There is deliberately no environment variable for it: agents inherit the
// environment of whatever started them.
//
//nolint:gosec // G101: a file path, not a credential.
const secretFile = ".claude/kontor-pairing-secret"

var (
	// ErrCode is every reason a code itself is refused; the caller learns no more.
	ErrCode = errors.New("this link has expired or was already used")
	// ErrPort means a valid code reached another Kontor than it was made for. A
	// program waiting on the port the user opened by mistake could otherwise pass
	// the code on to the real one.
	ErrPort = errors.New("this link is for another port than the one Kontor listens on")
	// ErrLocalhost: Kontor listens on 127.0.0.1 only, and a browser may try [::1]
	// first for "localhost", where any local program can listen.
	ErrLocalhost = errors.New("open Kontor as 127.0.0.1, not as localhost")
)

// SecretPath is where the pairing secret of the current user lives.
func SecretPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("pairing: resolve home dir: %w", err)
	}
	return filepath.Join(home, secretFile), nil
}

func readSecret(path string) (string, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- fixed name under the user's home
	if err != nil {
		return "", fmt.Errorf("pairing: read secret: %w", err)
	}
	secret := strings.TrimSpace(string(data))
	if len(secret) < minSecretLen {
		return "", fmt.Errorf("pairing: %s holds no usable secret", path)
	}
	return secret, nil
}

// EnsureSecret returns the secret at path, creating it when it is missing or
// unusable. The file is readable by its owner only.
func EnsureSecret(path string) (string, error) {
	secret, err := readSecret(path)
	if err == nil {
		// A copy or a restored backup can widen the mode.
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
			if err := os.Chmod(path, 0o600); err != nil {
				return "", fmt.Errorf("pairing: tighten secret file: %w", err)
			}
		}
		return secret, nil
	}
	if errors.Is(err, os.ErrPermission) {
		return "", err
	}
	if secret, err = randomHex(32); err != nil {
		return "", err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("pairing: create %s: %w", dir, err)
	}
	// CreateTemp opens with 0600; the rename means nobody reads half a secret.
	tmp, err := os.CreateTemp(dir, ".kontor-pairing-*")
	if err != nil {
		return "", fmt.Errorf("pairing: create secret file: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(secret + "\n")
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return "", fmt.Errorf("pairing: write secret file: %w", err)
	}
	return secret, nil
}

// NewCode mints a code for the Kontor on port with the secret at path, creating
// the secret when there is none. nonce identifies the code without being usable
// as one.
func NewCode(path, port string) (code, nonce string, err error) {
	secret, err := EnsureSecret(path)
	if err != nil {
		return "", "", err
	}
	if nonce, err = randomHex(16); err != nil {
		return "", "", err
	}
	payload := nonce + "." + strconv.FormatInt(time.Now().UnixMilli(), 10) + "." + port
	return payload + "." + mac(secret, "code", payload), nonce, nil
}

// Pairer is the server's side: it redeems codes and recognises paired browsers.
// A nil Pairer recognises nobody.
type Pairer struct {
	path    string
	port    string
	nonce   string // of this run; part of every proof
	started time.Time
	now     func() time.Time

	mu   sync.Mutex
	used map[string]time.Time // nonce -> when the code would have expired anyway

	seen atomic.Bool
}

// New returns a Pairer for the secret at path and the port this server listens on.
func New(path, port string) *Pairer {
	return &Pairer{path: path, port: port, nonce: rand.Text(), started: time.Now(), now: time.Now, used: map[string]time.Time{}}
}

// redeem spends a code. A code older than this process is refused even within
// its TTL, because the record of the codes already used did not survive the
// restart.
func (p *Pairer) redeem(secret, code string) error {
	payload, ok := verify(secret, "code", code)
	if !ok {
		return ErrCode
	}
	nonce, rest, _ := strings.Cut(payload, ".")
	issuedMs, port, _ := strings.Cut(rest, ".")
	ms, err := strconv.ParseInt(issuedMs, 10, 64)
	if err != nil {
		return ErrCode
	}
	issued, now := time.UnixMilli(ms), p.now()
	expires := issued.Add(CodeTTL)
	if !now.Before(expires) || issued.After(now.Add(clockSlack)) || issued.Before(p.started.Truncate(time.Millisecond)) {
		return ErrCode
	}
	if port != p.port {
		return ErrPort
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for n, exp := range p.used {
		if !now.Before(exp) {
			delete(p.used, n)
		}
	}
	if _, spent := p.used[nonce]; spent {
		return ErrCode
	}
	p.used[nonce] = expires
	return nil
}

// Redeemed reports whether the code with this nonce was spent here recently.
func (p *Pairer) Redeemed(nonce string) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.used[nonce]
	return ok
}

// Paired reports whether r, with this body, was sent by a paired browser.
func (p *Pairer) Paired(r *http.Request, body []byte) bool {
	if p == nil || isLocalhost(r) {
		return false
	}
	header := r.Header.Get(ProofHeader)
	i := strings.LastIndexByte(header, '.')
	if i < 0 {
		return false
	}
	pairing, proof := header[:i], header[i+1:]
	secret, err := readSecret(p.path)
	if err != nil {
		return false
	}
	want := mac(mac(secret, "page", pairing), "proof", p.nonce+"\n"+r.Method+" "+r.URL.Path+"\n"+string(body))
	if !hmac.Equal([]byte(proof), []byte(want)) {
		return false
	}
	// The proof covers the pairing too, its key is derived from it.
	fields := strings.Split(pairing, ".")
	if len(fields) != 3 || fields[2] != p.port {
		return false
	}
	unix, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || !p.now().Before(time.Unix(unix, 0)) {
		return false
	}
	p.seen.Store(true)
	return true
}

// Nonce is new with every start of the server, and no secret.
func (p *Pairer) Nonce() string {
	if p == nil {
		return ""
	}
	return p.nonce
}

// Seen reports whether a paired browser has shown up since this server started,
// so that nothing waits for an answer nobody can give.
func (p *Pairer) Seen() bool { return p != nil && p.seen.Load() }

// pair turns a code into a pairing, "<id>.<expiry>.<port>", and its key. The
// port keeps a program that holds it from passing a proof on to another Kontor
// of this user.
func (p *Pairer) pair(r *http.Request, code string) (pairing, key string, err error) {
	if p == nil {
		return "", "", ErrCode
	}
	if isLocalhost(r) {
		return "", "", ErrLocalhost
	}
	secret, err := readSecret(p.path)
	if err != nil {
		return "", "", ErrCode
	}
	id, err := randomHex(16)
	if err != nil {
		return "", "", err
	}
	if err := p.redeem(secret, code); err != nil {
		return "", "", err
	}
	pairing = id + "." + strconv.FormatInt(p.now().Add(pairingTTL).Unix(), 10) + "." + p.port
	return pairing, mac(secret, "page", pairing), nil
}

// SignDecision proves to the hook script that a decision comes from the Kontor
// that can read the pairing secret, and that it answers exactly this request.
// Without it, whatever holds Kontor's port while Kontor is down could answer
// "allow". hookscript/kontor-permission.sh computes the same value; the secret
// goes first and last so a plain SHA-256 cannot be extended.
func (p *Pairer) SignDecision(nonce string, request, decision []byte) (string, error) {
	if p == nil {
		return "", errors.New("pairing: no secret configured")
	}
	secret, err := readSecret(p.path)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(request)
	sum := sha256.Sum256([]byte(secret + "\n" + nonce + "\n" + hex.EncodeToString(digest[:]) + "\n" + string(decision) + "\n" + secret))
	return hex.EncodeToString(sum[:]), nil
}

func isLocalhost(r *http.Request) bool {
	return strings.EqualFold((&url.URL{Host: r.Host}).Hostname(), "localhost")
}

// verify splits "<payload>.<mac>" and returns the payload when the mac matches.
func verify(secret, purpose, value string) (string, bool) {
	i := strings.LastIndexByte(value, '.')
	if i < 0 {
		return "", false
	}
	payload := value[:i]
	return payload, hmac.Equal([]byte(value[i+1:]), []byte(mac(secret, purpose, payload)))
}

func mac(secret, purpose, payload string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(purpose + "|" + payload))
	return hex.EncodeToString(h.Sum(nil))
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("pairing: random: %w", err)
	}
	return hex.EncodeToString(b), nil
}
