package chatgpttoken

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/efi0ng/efiongs-fomo/command"
)

// LoginOptions are the test's stand-ins and the sign-in's limits.
type LoginOptions struct {
	Port int                // the first sign-in's loopback port (the docs' example, 1455); another free one when it is taken
	Open func(string) error // opens the browser; nil is the system's
	Wait time.Duration      // how long to wait for the browser (default 10 minutes)
}

func random() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return base64.RawURLEncoding.EncodeToString(raw)
}

// PKCE is a fresh verifier and its S256 challenge: "the base64url-encoded SHA-256 digest of the PKCE verifier, without padding".
func PKCE() (verifier, challenge string) {
	verifier = random()
	digest := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(digest[:])
}

func hostID() string {
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	raw[6], raw[8] = raw[6]&0x0f|0x40, raw[8]&0x3f|0x80 // a version 4 UUID, made once and kept with the registration
	return fmt.Sprintf("urn:uuid:%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16])
}

// AuthorizeURL is the sign-in address. A first sign-in registers (dynamic_agent_client and this utility's own name); a later one
// reuses the issued client id, leaves the name out and may name the saved email. No ID token is sent as a hint, so the address
// holds no secret and may be printed.
func (m *Manager) AuthorizeURL(saved *Record, host, redirect, state, nonce, challenge string) string {
	query := url.Values{"response_type": {"code"}, "redirect_uri": {redirect}, "scope": {scope}, "resource": {resource}, "state": {state},
		"nonce": {nonce}, "code_challenge_method": {"S256"}, "code_challenge": {challenge}, "ext_agent_host_id": {host}}
	if saved == nil {
		query.Set("client_id", registrationClient)
		query.Set("agent_name_hint", AgentName)
	} else {
		query.Set("client_id", saved.ClientID)
		if saved.Email != "" {
			query.Set("login_hint", saved.Email)
		}
	}
	return m.Endpoints.Authorize + "?" + query.Encode()
}

type callback struct {
	code, clientID string
	err            error
}

// readCallback checks a redirect's query: an OAuth error first, then the state, then the code.
func readCallback(query url.Values, state string) callback {
	if query.Get("state") != state {
		return callback{err: errors.New("the callback's state does not match this sign-in")}
	}
	if code := query.Get("error"); code != "" {
		if !codeShape.MatchString(code) {
			code = "error"
		}
		return callback{err: fmt.Errorf("ChatGPT did not authorize the sign-in (%s)", code)}
	}
	if query.Get("code") == "" {
		return callback{err: errors.New("the callback has no code")}
	}
	return callback{code: query.Get("code"), clientID: strings.TrimSpace(query.Get("client_id"))}
}

func listen(port int) (net.Listener, error) {
	if listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
		return listener, nil
	}
	return net.Listen("tcp", "127.0.0.1:0") // "Later sign-ins may use another available port"; OpenCode registers on a free port too
}

// openBrowser is the platform-bound piece of the sign-in: each system's own opener, run without a shell.
func openBrowser(address string) error {
	switch runtime.GOOS {
	case "windows":
		return command.New("rundll32", "url.dll,FileProtocolHandler", address).Start()
	case "darwin":
		return command.New("open", address).Start()
	default:
		return command.New("xdg-open", address).Start()
	}
}

// Login signs in through the browser with a loopback redirect and saves the registration and its tokens. A store that is missing
// or damaged is replaced; a stored registration is reused. The docs offer no device-code path.
func (m *Manager) Login(options LoginOptions) error {
	saved, _ := m.Load()
	if saved != nil && saved.ClientID == "" {
		saved = &Record{HostID: saved.HostID} // the host keeps its id; the client is new
	}
	host := hostID()
	if saved != nil && saved.HostID != "" {
		host = saved.HostID
	}
	var returning *Record
	if saved != nil && saved.ClientID != "" {
		returning = saved
	}
	if options.Port == 0 {
		options.Port = 1455
	}
	if options.Wait == 0 {
		options.Wait = 10 * time.Minute
	}
	listener, err := listen(options.Port)
	if err != nil {
		return fmt.Errorf("no loopback port to listen on: %w", err)
	}
	defer listener.Close()
	redirect := fmt.Sprintf("http://127.0.0.1:%d%s", listener.Addr().(*net.TCPAddr).Port, callbackPath)
	verifier, challenge := PKCE()
	state, nonce := random(), random()
	arrived := make(chan callback, 2)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != callbackPath {
			http.NotFound(w, r)
			return
		}
		result := readCallback(r.URL.Query(), state)
		if result.err != nil {
			http.Error(w, "Sign-in not completed: "+result.err.Error(), http.StatusBadRequest)
		} else {
			fmt.Fprintln(w, "Signed in to the efiongs-fomo monitor. You can close this window.")
		}
		select {
		case arrived <- result:
		default:
		}
	})}
	go server.Serve(listener)
	defer server.Close()

	open := options.Open
	if open == nil {
		open = openBrowser
	}
	if err := open(m.AuthorizeURL(returning, host, redirect, state, nonce, challenge)); err != nil {
		return errors.New("the browser could not be opened")
	}
	var result callback
	select {
	case result = <-arrived:
	case <-time.After(options.Wait):
		return errors.New("no sign-in arrived in time")
	}
	if result.err != nil {
		return result.err
	}
	clientID := result.clientID
	if returning != nil {
		// "On reauthorization, the callback may omit client_id ... If the callback supplies a different client ID, reject the result".
		if clientID != "" && clientID != returning.ClientID {
			return errors.New("ChatGPT returned a different client_id than this registration's; nothing was saved")
		}
		clientID = returning.ClientID
	}
	if clientID == "" || clientID == registrationClient {
		return errors.New("the callback has no issued client_id: registration is incomplete")
	}
	answer, err := m.token(url.Values{"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {result.code},
		"code_verifier": {verifier}, "redirect_uri": {redirect}, "resource": {resource}}, false)
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Fields(answer.Scope), directScope) {
		return fmt.Errorf("the sign-in was not granted %s (ChatGPT plan use): nothing was saved", directScope)
	}
	subject, email, err := m.verifyIDToken(answer.IDToken, clientID, nonce)
	if err != nil {
		return err
	}
	if returning != nil && returning.Subject != "" && returning.Subject != subject {
		return errors.New("the sign-in is for a different ChatGPT account than this registration's; nothing was saved")
	}
	rec := &Record{ClientID: clientID, HostID: host, Subject: subject, Email: email}
	answer.into(rec, m.Now())
	if err := m.save(rec); err != nil {
		return fmt.Errorf("the tokens could not be saved: %w", err)
	}
	return nil
}

// verifyIDToken checks the ID token as the docs' step 4 asks: RS256 signature against the published keys, issuer, audience
// (the issued client id), expiry and this attempt's nonce. It returns the subject and the email.
func (m *Manager) verifyIDToken(token, clientID, nonce string) (string, string, error) {
	bad := func(what string) (string, string, error) {
		return "", "", errors.New("the id_token is not valid (" + what + "); nothing was saved")
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return bad("shape")
	}
	var header struct{ Alg, Kid string }
	var claims struct {
		Iss, Sub, Nonce, Email string
		Aud                    json.RawMessage
		Exp                    float64
	}
	if !decodePart(parts[0], &header) || !decodePart(parts[1], &claims) || header.Alg != "RS256" {
		return bad("header or claims")
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return bad("signature encoding")
	}
	var found discovery
	if err := m.getJSON(m.Endpoints.Discovery, &found); err != nil || found.JWKSURI == "" {
		return bad("the discovery document gave no jwks_uri")
	}
	var keys struct {
		Keys []struct{ Kty, Kid, N, E string }
	}
	if err := m.getJSON(found.JWKSURI, &keys); err != nil {
		return bad("the signing keys could not be read")
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	signed := false
	for _, key := range keys.Keys {
		n, errN := base64.RawURLEncoding.DecodeString(key.N)
		e, errE := base64.RawURLEncoding.DecodeString(key.E)
		if key.Kty != "RSA" || errN != nil || errE != nil || (header.Kid != "" && key.Kid != header.Kid) {
			continue
		}
		public := &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
		if rsa.VerifyPKCS1v15(public, crypto.SHA256, digest[:], signature) == nil {
			signed = true
			break
		}
	}
	var one string
	var many []string
	_ = json.Unmarshal(claims.Aud, &one)
	_ = json.Unmarshal(claims.Aud, &many)
	switch {
	case !signed:
		return bad("signature")
	case claims.Iss != issuer:
		return bad("iss")
	case one != clientID && !slices.Contains(many, clientID):
		return bad("aud")
	case claims.Nonce != nonce:
		return bad("nonce")
	case int64(claims.Exp) <= m.Now().Unix():
		return bad("exp")
	case strings.TrimSpace(claims.Sub) == "":
		return bad("sub")
	}
	return claims.Sub, claims.Email, nil
}

func decodePart(part string, into any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	return err == nil && json.Unmarshal(raw, into) == nil
}
