// Package workbuddy is the built-in WorkBuddy reverse proxy: a Go port of
// the WorkBuddy client and proxy that Veylo shipped as the runtime plugin
// @veylo/workbuddy-client, itself a port of magpie-community/plugins.
//
// The plugin is official: it is compiled into the binary, runs in process,
// and exposes one settings page (the reverse proxy) plus a local OpenAI-compatible
// endpoint. Only WorkBuddy is proxied; no other host is ever contacted.
package workbuddy

import (
	"encoding/json"
	"time"
)

// PluginID is both the plugin_state namespace and the provider label.
const PluginID = "workbuddy"

// ProviderName is the display name registered in the model list.
const ProviderName = "WorkBuddy"

// AuthType is how an account is authenticated.
type AuthType string

const (
	AuthOAuth AuthType = "oauth"
	AuthAPI   AuthType = "api"
)

// Credentials is one account's tokens and where they are served.
type Credentials struct {
	Type             AuthType `json:"type"`
	Access           string   `json:"access"`
	Refresh          string   `json:"refresh"`
	Expires          int64    `json:"expires"`
	RefreshExpiresAt int64    `json:"refreshExpiresAt"`
	UID              string   `json:"uid"`
	AccountID        string   `json:"accountId"`
	Domain           string   `json:"domain"`
	TokenType        string   `json:"tokenType"`
	EnterpriseID     string   `json:"enterpriseId"`
	Key              string   `json:"key"`
}

// UsageWindow is one card of an account's credits.
type UsageWindow struct {
	Name      string   `json:"name"`
	Used      *float64 `json:"used,omitempty"`
	Amount    *float64 `json:"amount,omitempty"`
	Limit     *float64 `json:"limit,omitempty"`
	Balance   *float64 `json:"balance,omitempty"`
	Unit      *string  `json:"unit,omitempty"`
	Display   *string  `json:"display,omitempty"`
	ResetsAt  *string  `json:"resetsAt,omitempty"`
	RunsOutAt *string  `json:"runsOutAt,omitempty"`
	Span      *float64 `json:"span,omitempty"`
	Models    []string `json:"models,omitempty"`
	Refused   bool     `json:"refused"`
	Aside     bool     `json:"aside"`
	RunsOut   *float64 `json:"runsOut,omitempty"`
	NotModels []string `json:"notModels,omitempty"`
}

// Usage is one account's credit card.
type Usage struct {
	Plan    *string       `json:"plan"`
	Windows []UsageWindow `json:"windows"`
	SignIn  *string       `json:"signIn"`
	Error   *string       `json:"error"`
}

// CheckinOutcome is the result of a daily check-in.
type CheckinOutcome string

const (
	CheckinDone       CheckinOutcome = "done"
	CheckinClaimed    CheckinOutcome = "claimed"
	CheckinIneligible CheckinOutcome = "ineligible"
	CheckinInactive   CheckinOutcome = "inactive"
	CheckinFailed     CheckinOutcome = "failed"
)

// Checkin is what came of an account's check-in on Day (Beijing time).
type Checkin struct {
	At        int64          `json:"at"`
	Day       string         `json:"day"`
	Outcome   CheckinOutcome `json:"outcome"`
	Credit    *float64       `json:"credit,omitempty"`
	Streak    *int           `json:"streak,omitempty"`
	Message   string         `json:"message,omitempty"`
	NextTryAt int64          `json:"nextTryAt"`
}

// Account is a signed-in WorkBuddy account as stored.
type Account struct {
	ID               string   `json:"id"`
	Label            string   `json:"label"`
	UID              string   `json:"uid"`
	AuthType         AuthType `json:"authType"`
	Access           string   `json:"access"`
	Refresh          string   `json:"refresh"`
	Expires          int64    `json:"expires"`
	RefreshExpiresAt int64    `json:"refreshExpiresAt"`
	Domain           string   `json:"domain"`
	TokenType        string   `json:"tokenType"`
	EnterpriseID     string   `json:"enterpriseId"`
	APIKey           string   `json:"apiKey"`
	Plan             string   `json:"plan"`
	Status           string   `json:"status"` // ok | expired | error
	StatusMessage    string   `json:"statusMessage"`
	Usage            *Usage   `json:"usage"`
	UsageAt          *int64   `json:"usageAt"`
	RestUntil        int64    `json:"restUntil"`
	RestReason       string   `json:"restReason"`
	Checkin          *Checkin `json:"checkin"`
	CreatedAt        int64    `json:"createdAt"`
	UpdatedAt        int64    `json:"updatedAt"`
}

// CredentialsOf returns the account's credentials.
func (a Account) Credentials() Credentials {
	return Credentials{
		Type:             a.AuthType,
		Access:           a.Access,
		Refresh:          a.Refresh,
		Expires:          a.Expires,
		RefreshExpiresAt: a.RefreshExpiresAt,
		UID:              a.UID,
		AccountID:        a.Label,
		Domain:           a.Domain,
		TokenType:        a.TokenType,
		EnterpriseID:     a.EnterpriseID,
		Key:              a.APIKey,
	}
}

// Model is one model WorkBuddy serves over chat completions.
type Model struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ContextWindow int      `json:"contextWindow"`
	Reasoning     bool     `json:"reasoning"`
	Vision        bool     `json:"vision"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
}

// AccountView is one account as the settings page sees it.
type AccountView struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	UID           string   `json:"uid"`
	Kind          string   `json:"kind"` // browser | api_key
	Plan          *string  `json:"plan"`
	Preferred     bool     `json:"preferred"`
	Status        string   `json:"status"`
	StatusMessage *string  `json:"statusMessage"`
	Usage         *Usage   `json:"usage"`
	UsageAt       *int64   `json:"usageAt"`
	CheckedIn     bool     `json:"checkedInToday"`
	Checkin       *Checkin `json:"checkin"`
	CreatedAt     int64    `json:"createdAt"`
	RestUntil     int64    `json:"restUntil"`
	RestReason    *string  `json:"restReason"`
}

// ProxyView is the reverse proxy's state for the settings page.
type ProxyView struct {
	Enabled         bool   `json:"enabled"`
	Running         bool   `json:"running"`
	Port            int    `json:"port"`
	Endpoint        string `json:"endpoint"`
	ProviderID      string `json:"providerId"`
	ProviderState   string `json:"providerState"` // disabled | registered | missing | conflict | error
	ProviderMessage string `json:"providerMessage"`
}

// Snapshot is one render of the whole page.
type Snapshot struct {
	Accounts    []AccountView `json:"accounts"`
	Proxy       ProxyView     `json:"proxy"`
	AutoCheckin bool          `json:"autoCheckin"`
}

// LoginState is one browser sign-in attempt's state.
type LoginState string

const (
	LoginWaiting LoginState = "waiting"
	LoginDone    LoginState = "done"
	LoginFailed  LoginState = "failed"
)

// LoginEvent is emitted when a sign-in starts, finishes or fails.
type LoginEvent struct {
	LoginID   string     `json:"loginId"`
	State     LoginState `json:"state"`
	AccountID string     `json:"accountId"`
	Message   string     `json:"message"`
}

// SignIn is a started browser authorization.
type SignIn struct {
	URL          string
	Instructions string
	state        string
}

// ModelList is the account's live catalogue, or the static fallback.
type ModelList []Model

// nowMillis is the wall clock in milliseconds. Tests that need a fixed time
// inject one through Service.Deps.Now instead of replacing this function.
func nowMillis() int64 { return time.Now().UnixMilli() }

func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func floatPtr(f float64) *float64 { return &f }

func compactNumber(n float64) string {
	raw, _ := json.Marshal(n)
	return string(raw)
}
