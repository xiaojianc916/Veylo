package workbuddy

// Session is one account's channel to WorkBuddy: it keeps the credentials
// current, prepares every chat, renews once on a 401, and repairs the two 400
// refusals WorkBuddy is known to make of agent clients.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
)

// ChatResult is one successful or failed attempt at WorkBuddy.
type ChatResult struct {
	Response *http.Response
	Names    map[string]string
	// Scope is the extra_fields store's key for this conversation.
	Scope string
	// Renewed is true when the answer came from a token refreshed on a 401,
	// which takes an earlier "sign in again" mark off the account.
	Renewed bool
}

// NewSession creates a channel for an account. onUpdate persists renewed
// tokens; it may be nil.
func NewSession(c *client, salt, accountID string, store *extraStore, creds Credentials, onUpdate func(Credentials)) *Session {
	return &Session{client: c, salt: salt, accountID: accountID, extras: store, creds: creds, update: onUpdate}
}

type Session struct {
	client    *client
	salt      string
	accountID string
	extras    *extraStore

	mu     sync.Mutex
	creds  Credentials
	update func(Credentials)

	modelsMu sync.Mutex
	modelsAt int64
	models   []Model
}

// Credentials returns the account's current tokens.
func (s *Session) Credentials() Credentials {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creds
}

func (s *Session) save(c Credentials) {
	s.mu.Lock()
	s.creds = c
	s.mu.Unlock()
	if s.update != nil {
		s.update(c)
	}
}

// fresh serializes renewal on one account.
func (s *Session) fresh(ctx context.Context) (Credentials, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := s.client.fresh(ctx, s.creds, func(c Credentials) {
		s.creds = c
		if s.update != nil {
			s.update(c)
		}
	})
	if err == nil {
		s.creds = next
	}
	return next, err
}

// effortList is the account's live catalogue, cached five minutes; the
// static list is the fallback.
func (s *Session) effortList(ctx context.Context, creds Credentials) []Model {
	s.modelsMu.Lock()
	if s.models != nil && nowMillis()-s.modelsAt < 5*60*1000 {
		list := s.models
		s.modelsMu.Unlock()
		return list
	}
	s.modelsMu.Unlock()
	list, err := s.client.liveModels(ctx, creds)
	if err != nil || len(list) == 0 {
		list = staticModels()
	}
	s.modelsMu.Lock()
	at := nowMillis()
	s.modelsAt, s.models = at, list
	s.modelsMu.Unlock()
	return list
}

// Fetch sends one OpenAI chat request as this account.
func (s *Session) Fetch(ctx context.Context, raw []byte, session string) (*ChatResult, error) {
	creds, err := s.fresh(ctx)
	if err != nil {
		return nil, err
	}
	if creds.Type == AuthAPI && creds.Key == "" {
		return nil, &Error{Message: msgNoAPIKey}
	}
	list := s.effortList(ctx, creds)
	prep, err := prepareChat(raw, list, session, creds, s.salt, s.extras)
	if err != nil {
		return nil, err
	}
	res, renewed, err := s.sendChat(ctx, creds, prep, session, raw)
	if err != nil {
		return nil, err
	}
	if renewed {
		res.Header.Set("X-Magpie-Sign-In", "renewed")
	} else if res.StatusCode < 400 {
		res.Header.Set("X-Magpie-Sign-In", "kept")
	}
	return &ChatResult{Response: res, Names: prep.names, Scope: prep.scope, Renewed: renewed}, nil
}

func (s *Session) sendChat(ctx context.Context, creds Credentials, prep *preparedChat, session string, original []byte) (*http.Response, bool, error) {
	post := func(c Credentials, body []byte) (*http.Response, error) {
		h := chatHeaders(c)
		chat := prep.body
		// ids are the account's own: set them for whichever token answers.
		attend(h, chat, session, scopeOf(c), s.salt)
		gz := gzipBody(body)
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", fmt.Sprint(len(gz)))
		return s.client.send(ctx, http.MethodPost, s.client.baseURL+"/v2/chat/completions", h, gz)
	}
	res, err := post(creds, prep.raw)
	if err != nil {
		return nil, false, err
	}
	if res.StatusCode == http.StatusUnauthorized {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		res.Body.Close()
		next, refreshErr := s.client.refresh(ctx, creds)
		if refreshErr != nil {
			signIn := "kept"
			if e, ok := refreshErr.(*Error); ok && e.Bare {
				signIn = "expired"
			}
			return signInResponse("WorkBuddy rejected this sign-in; sign in again.", signIn), false, nil
		}
		s.save(next)
		creds = next
		again, err := post(creds, prep.raw)
		if err != nil {
			return nil, false, err
		}
		if again.StatusCode == http.StatusUnauthorized {
			invalid := strings.Contains(strings.ToLower(again.Header.Get("WWW-Authenticate")), "invalid_token")
			_, _ = io.Copy(io.Discard, io.LimitReader(again.Body, 4096))
			again.Body.Close()
			signIn := "kept"
			if invalid {
				signIn = "expired"
			}
			return signInResponse("WorkBuddy rejected the renewed token; sign in again.", signIn), false, nil
		}
		return s.recover400(ctx, creds, again, prep, session, true)
	}
	return s.recover400(ctx, creds, res, prep, session, false)
}

// recover400 handles WorkBuddy's refusals of agent-shaped chats: a channel
// refusal (system prompt as the user's words), a chat ending with tool
// results then a user message, and a foreign thinking signature.
func (s *Session) recover400(ctx context.Context, creds Credentials, res *http.Response, prep *preparedChat, session string, renewed bool) (*http.Response, bool, error) {
	triedTools, triedSystem, triedSignature, triedExtra := false, false, false, false
	for attempt := 0; attempt < 3 && res.StatusCode == http.StatusBadRequest; attempt++ {
		body, err := io.ReadAll(io.LimitReader(res.Body, maxErrorBytes+1))
		res.Body.Close()
		if err != nil {
			return rebuildResponse(res, body), renewed, nil
		}
		changed := false
		switch {
		case !triedSystem && refusedWordsPattern().Match(body):
			triedSystem = true
			changed = systemAsUser(prep.body)
		case !triedTools && afterToolsPattern().Match(body):
			triedTools = true
			changed = replyAfterTools(prep.body)
		case !triedExtra && badSignaturePattern().Match(body) && prep.signed > 0:
			triedExtra = true
			changed = withoutExtraFields(prep.body)
		case !triedSignature && badSignaturePattern().Match(body):
			triedSignature = true
			changed = withoutThinking(prep.body)
		}
		if !changed {
			return rebuildResponse(res, body), renewed, nil
		}
		raw, _ := json.Marshal(prep.body)
		prep.raw = raw
		h := chatHeaders(creds)
		attend(h, prep.body, session, scopeOf(creds), s.salt)
		gz := gzipBody(raw)
		h.Set("Content-Encoding", "gzip")
		h.Set("Content-Length", fmt.Sprint(len(gz)))
		next, err := s.client.send(ctx, http.MethodPost, s.client.baseURL+"/v2/chat/completions", h, gz)
		if err != nil {
			return rebuildResponse(res, body), renewed, err
		}
		res = next
	}
	return res, renewed, nil
}

func rebuildResponse(template *http.Response, body []byte) *http.Response {
	res := &http.Response{
		Status:     template.Status,
		StatusCode: template.StatusCode,
		Header:     template.Header.Clone(),
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    template.Request,
	}
	return res
}

func signInResponse(message, signIn string) *http.Response {
	payload, _ := json.Marshal(map[string]any{
		"error": map[string]any{"message": message, "type": "authentication_error", "code": 401},
	})
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Magpie-Sign-In", signIn)
	return &http.Response{
		Status:     "401 Unauthorized",
		StatusCode: http.StatusUnauthorized,
		Header:     h,
		Body:       io.NopCloser(bytes.NewReader(payload)),
	}
}

// Usage reads the account's credits.
func (s *Session) Usage(ctx context.Context) (Usage, error) {
	creds, err := s.fresh(ctx)
	if err != nil {
		return Usage{}, err
	}
	return s.client.Usage(ctx, creds, s.save)
}

// Checkin claims the account's daily credits.
func (s *Session) Checkin(ctx context.Context) (Checkin, error) {
	creds, err := s.fresh(ctx)
	if err != nil {
		return Checkin{}, err
	}
	return s.client.Checkin(ctx, creds, s.save)
}
