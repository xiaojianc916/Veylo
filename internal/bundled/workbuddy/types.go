package workbuddy

import (
	"time"
)

const PluginID = "workbuddy"

const ProviderName = "WorkBuddy"

type AuthType string

const (
	AuthOAuth AuthType = "oauth"
	AuthAPI   AuthType = "api"
)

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

type Usage struct {
	Plan    *string       `json:"plan"`
	Windows []UsageWindow `json:"windows"`
	SignIn  *string       `json:"signIn"`
	Error   *string       `json:"error"`
}

type CheckinOutcome string

const (
	CheckinDone       CheckinOutcome = "done"
	CheckinClaimed    CheckinOutcome = "claimed"
	CheckinIneligible CheckinOutcome = "ineligible"
	CheckinInactive   CheckinOutcome = "inactive"
	CheckinFailed     CheckinOutcome = "failed"
)

type Checkin struct {
	At        int64          `json:"at"`
	Day       string         `json:"day"`
	Outcome   CheckinOutcome `json:"outcome"`
	Credit    *float64       `json:"credit,omitempty"`
	Streak    *int           `json:"streak,omitempty"`
	Message   string         `json:"message,omitempty"`
	NextTryAt int64          `json:"nextTryAt"`
}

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
	Status           string   `json:"status"`
	StatusMessage    string   `json:"statusMessage"`
	Usage            *Usage   `json:"usage"`
	UsageAt          *int64   `json:"usageAt"`
	RestUntil        int64    `json:"restUntil"`
	RestReason       string   `json:"restReason"`
	Checkin          *Checkin `json:"checkin"`
	CreatedAt        int64    `json:"createdAt"`
	UpdatedAt        int64    `json:"updatedAt"`
}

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

type Model struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	ContextWindow int      `json:"contextWindow"`
	Reasoning     bool     `json:"reasoning"`
	Vision        bool     `json:"vision"`
	Efforts       []string `json:"efforts,omitempty"`
	DefaultEffort string   `json:"defaultEffort,omitempty"`
}

type AccountView struct {
	ID            string   `json:"id"`
	Label         string   `json:"label"`
	UID           string   `json:"uid"`
	Kind          string   `json:"kind"`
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

type ProxyView struct {
	Enabled         bool   `json:"enabled"`
	Running         bool   `json:"running"`
	Port            int    `json:"port"`
	Endpoint        string `json:"endpoint"`
	ProviderID      string `json:"providerId"`
	ProviderState   string `json:"providerState"`
	ProviderMessage string `json:"providerMessage"`
}

type Snapshot struct {
	Accounts    []AccountView `json:"accounts"`
	Proxy       ProxyView     `json:"proxy"`
	AutoCheckin bool          `json:"autoCheckin"`
}

type LoginState string

const (
	LoginWaiting LoginState = "waiting"
	LoginDone    LoginState = "done"
	LoginFailed  LoginState = "failed"
)

type LoginEvent struct {
	LoginID   string     `json:"loginId"`
	State     LoginState `json:"state"`
	AccountID string     `json:"accountId"`
	Message   string     `json:"message"`
}

type SignIn struct {
	URL          string
	Instructions string
	state        string
}

type ModelList []Model

func nowMillis() int64 { return time.Now().UnixMilli() }

func stringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func floatPtr(f float64) *float64 { return &f }
