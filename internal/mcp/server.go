// Package mcp is the MCP server of slidev-spot at POST /mcp: JSON-RPC 2.0
// over the Streamable HTTP transport, one JSON reply per request, with no
// session and no server-sent events. Every request carries an OAuth access
// token for PUBLIC_URL/mcp (see internal/oauth), and the tools act as the
// token's user with the role of a user, under the same visibility rule as
// the app (see tools.go).
package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/riita10069/slidev-spot/internal/auth"
	"github.com/riita10069/slidev-spot/internal/config"
	"github.com/riita10069/slidev-spot/internal/decks"
	"github.com/riita10069/slidev-spot/internal/identity"
	"github.com/riita10069/slidev-spot/internal/oauth"
	"github.com/riita10069/slidev-spot/internal/usage"
)

// Path is where the server is mounted, and ResourceMetadataPath where its
// protected resource metadata (RFC 9728) is published.
const (
	Path                 = "/mcp"
	ResourceMetadataPath = "/.well-known/oauth-protected-resource" + Path
)

// protocolVersions are the MCP revisions the server speaks, newest first.
var protocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26"}

// maxBody bounds a request body; the largest is a tools/call with a query.
const maxBody = 64 << 10

// JSON-RPC 2.0 error codes.
const (
	codeParseError     = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
)

// Options are what the server serves from.
type Options struct {
	Decks     *decks.Service
	Users     *auth.Service   // the user behind a token
	OAuth     *oauth.Service  // checks the access tokens
	PublicURL string          // the app origin, for deck URLs and the metadata URL
	Log       *slog.Logger    // nil discards
	Usage     *usage.Recorder // counts the tool calls that succeed; nil counts nothing
}

// Server serves POST /mcp.
type Server struct {
	decks     *decks.Service
	users     *auth.Service
	oauth     *oauth.Service
	publicURL string // without a trailing slash
	origin    string // PUBLIC_URL as scheme://host:port
	challenge string // the WWW-Authenticate value of a 401 without a token
	log       *slog.Logger
	usage     *usage.Recorder
}

// New returns the server.
func New(o Options) *Server {
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	publicURL := strings.TrimRight(o.PublicURL, "/")
	origin, _ := config.Origin("PUBLIC_URL", o.PublicURL) // config.Load validated it
	return &Server{
		decks:     o.Decks,
		users:     o.Users,
		oauth:     o.OAuth,
		publicURL: publicURL,
		origin:    origin,
		challenge: `Bearer resource_metadata="` + publicURL + ResourceMetadataPath + `", scope="` + oauth.Scope + `"`,
		log:       log,
		usage:     o.Usage,
	}
}

// message is one JSON-RPC message from the client: a request (method and
// id), a notification (method, no id) or a response (result or error, id).
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  *string         `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

var nullID = json.RawMessage("null")

// ServeHTTP answers one JSON-RPC message. Only POST is served: the server
// opens no event stream (GET) and has no session to end (DELETE). The
// token is checked on every request, before the body is read.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodPost {
		h.Set("Allow", http.MethodPost)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	// A page in a browser on another origin (DNS rebinding included, where
	// the Host is the attacker's name) never reaches the tools.
	if o := r.Header.Get("Origin"); o != "" && !s.sameOrigin(o) {
		writeJSON(w, http.StatusForbidden, response{JSONRPC: "2.0", ID: nullID,
			Error: &rpcError{codeInvalidRequest, "Requests from another origin are refused."}})
		return
	}
	user, err := s.authenticate(r)
	if err != nil {
		s.refuse(w, r, err)
		return
	}
	if v := r.Header.Get("Mcp-Protocol-Version"); v != "" && !slices.Contains(protocolVersions, v) {
		writeJSON(w, http.StatusBadRequest, response{JSONRPC: "2.0", ID: nullID,
			Error: &rpcError{codeInvalidRequest, "Unsupported MCP-Protocol-Version. This server speaks " + strings.Join(protocolVersions, ", ") + "."}})
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge, response{JSONRPC: "2.0", ID: nullID,
				Error: &rpcError{codeInvalidRequest, "The request is too large."}})
		}
		return
	}
	status, reply := s.handle(r.Context(), user, body)
	if reply == nil {
		w.WriteHeader(status)
		return
	}
	writeJSON(w, status, reply)
}

// sameOrigin reports whether the Origin header names PUBLIC_URL's origin,
// a default port written or not.
func (s *Server) sameOrigin(header string) bool {
	got, err := config.Origin("Origin", header)
	return err == nil && got == s.origin
}

// errNoToken is a request without an Authorization header.
var errNoToken = errors.New("mcp: no token")

// authenticate returns the user of the request's access token, with the
// role of a user whatever theirs is: the consent page promises a client
// that user's access to decks, never admin rights. Only an OAuth access
// token whose audience is PUBLIC_URL/mcp passes; a personal API token, a
// token only for the deck API and a session cookie do not.
func (s *Server) authenticate(r *http.Request) (identity.User, error) {
	if _, ok := r.Header["Authorization"]; !ok {
		return identity.User{}, errNoToken
	}
	raw := bearerToken(r)
	if raw == "" {
		return identity.User{}, auth.ErrInvalidToken
	}
	userID, _, err := s.oauth.AuthenticateAccess(r.Context(), raw, s.oauth.MCPResource())
	if errors.Is(err, oauth.ErrInvalidToken) {
		return identity.User{}, auth.ErrInvalidToken
	}
	if err != nil {
		return identity.User{}, err
	}
	u, err := s.users.TokenUser(r.Context(), userID)
	if err != nil {
		return identity.User{}, err
	}
	u.Role = identity.RoleUser
	return u, nil
}

// refuse answers a request that authenticate turned away: 401 with the
// challenge that points the client at the resource metadata, and
// error="invalid_token" when a token was sent.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errNoToken):
		w.Header().Set("WWW-Authenticate", s.challenge)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated",
			"error_description": "This MCP server needs an OAuth access token; see the resource metadata."})
	case errors.Is(err, auth.ErrInvalidToken):
		w.Header().Set("WWW-Authenticate", s.challenge+`, error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_token",
			"error_description": "The access token is malformed, expired or revoked, or not for this server. Authorize again."})
	default:
		s.log.Error("mcp request failed", "err", err)
		writeJSON(w, http.StatusInternalServerError, response{JSONRPC: "2.0", ID: nullID,
			Error: &rpcError{codeInternal, "Internal error."}})
	}
}

// handle answers the body, one JSON-RPC message, with the HTTP status and
// the reply (nil for 202 Accepted with no body). A batch is refused: MCP
// sends one message per request.
func (s *Server) handle(ctx context.Context, user identity.User, body []byte) (int, *response) {
	invalid := func(id json.RawMessage, text string) (int, *response) {
		return http.StatusBadRequest, &response{JSONRPC: "2.0", ID: id, Error: &rpcError{codeInvalidRequest, text}}
	}
	if !json.Valid(body) {
		return http.StatusBadRequest, &response{JSONRPC: "2.0", ID: nullID, Error: &rpcError{codeParseError, "Parse error: the body is not JSON."}}
	}
	trimmed := bytes.TrimLeft(body, " \t\r\n")
	if trimmed[0] == '[' {
		return invalid(nullID, "Batches are not supported: send one JSON-RPC message per request.")
	}
	var m message
	if trimmed[0] != '{' || json.Unmarshal(body, &m) != nil {
		return invalid(nullID, "Invalid request: send one JSON-RPC 2.0 message object.")
	}
	id := m.ID
	if id != nil && !validID(id) {
		return invalid(nullID, "Invalid request: the id must be a string or a number.")
	}
	if id == nil {
		id = nullID
	}
	if m.JSONRPC != "2.0" {
		return invalid(id, `Invalid request: jsonrpc must be "2.0".`)
	}
	if m.Method == nil {
		// A response to the server: it sends no requests, so there is
		// nothing to do with it but take it.
		if m.ID != nil && (m.Result != nil || m.Error != nil) {
			return http.StatusAccepted, nil
		}
		return invalid(id, "Invalid request: a method is needed.")
	}
	if m.ID == nil {
		// A notification (notifications/initialized, cancelled, ...): the
		// server has nothing to keep or stop, so it is only accepted.
		return http.StatusAccepted, nil
	}
	result, rerr := s.call(ctx, user, *m.Method, m.Params)
	if rerr != nil {
		return http.StatusOK, &response{JSONRPC: "2.0", ID: id, Error: rerr}
	}
	return http.StatusOK, &response{JSONRPC: "2.0", ID: id, Result: result}
}

// validID reports whether the raw id is a string or a number; MCP allows
// no null id.
func validID(raw json.RawMessage) bool {
	switch raw[0] {
	case '"':
		return true
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return true
	}
	return false
}

// call runs one request's method.
func (s *Server) call(ctx context.Context, user identity.User, method string, params json.RawMessage) (any, *rpcError) {
	switch method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if !decodeParams(params, &p) {
			return nil, &rpcError{codeInvalidParams, "Invalid params: initialize takes an object."}
		}
		version := protocolVersions[0]
		if slices.Contains(protocolVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "slidev-spot", "version": serverVersion()},
			"instructions":    instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": toolList}, nil
	case "tools/call":
		var p struct {
			Name      *string         `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if !decodeParams(params, &p) || p.Name == nil {
			return nil, &rpcError{codeInvalidParams, "Invalid params: tools/call needs a tool name in params.name."}
		}
		args := p.Arguments
		if args == nil || string(args) == "null" {
			args = json.RawMessage("{}")
		}
		if bytes.TrimLeft(args, " \t\r\n")[0] != '{' {
			return nil, &rpcError{codeInvalidParams, "Invalid params: params.arguments must be an object."}
		}
		tool, ok := tools[*p.Name]
		if !ok {
			return nil, &rpcError{codeInvalidParams, "Unknown tool. The tools are search_decks, read_deck and set_visibility."}
		}
		s.log.Info("mcp tool call", "tool", *p.Name, "user", user.ID)
		res, err := tool(s, ctx, user, args)
		if err != nil {
			s.log.Error("mcp tool failed", "tool", *p.Name, "user", user.ID, "err", err)
			return nil, &rpcError{codeInternal, "Internal error."}
		}
		if !res.IsError {
			// Through /mcp, whatever the token; nothing of the call
			// but its kind is counted.
			s.usage.Record(toolKinds[*p.Name], usage.MCP)
		}
		return res, nil
	}
	return nil, &rpcError{codeMethodNotFound, "Method not found."}
}

// decodeParams decodes params, an object or absent, into v.
func decodeParams(params json.RawMessage, v any) bool {
	if params == nil || string(params) == "null" {
		return true
	}
	if bytes.TrimLeft(params, " \t\r\n")[0] != '{' {
		return false
	}
	return json.Unmarshal(params, v) == nil
}

// serverVersion is the module's version as built, or "dev".
func serverVersion() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// bearerToken returns the token of the one "Bearer <token>" Authorization
// header (the scheme in any case), or "" when the header is malformed, has
// another scheme or is sent more than once.
func bearerToken(r *http.Request) string {
	vs := r.Header.Values("Authorization")
	if len(vs) != 1 {
		return ""
	}
	scheme, token, ok := strings.Cut(vs[0], " ")
	token = strings.TrimLeft(token, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || token == "" || strings.ContainsAny(token, " \t") {
		return ""
	}
	return token
}

// marshal is json.Marshal without HTML escaping, so the Markdown of a page
// reads as written.
func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		panic(err) // plain values only
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(marshal(v))
	w.Write([]byte("\n"))
}
