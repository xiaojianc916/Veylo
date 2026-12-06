package workbuddy

// Message keys the service stores and the page translates.
//
// Stored rows keep the key instead of a sentence, so switching the app's
// language does not require re-reading every account, and an old row that holds
// plain text still renders: the page shows an unknown key as it is.
const (
	msgNeedSignIn        = "wbMsgNeedSignIn"
	msgAccountRestricted = "wbMsgAccountRestricted"
	msgCreditsExhausted  = "wbMsgCreditsExhausted"
	msgTooManyRequests   = "wbMsgTooManyRequests"
	msgModelUnavailable  = "wbMsgModelUnavailable"
	msgUpstreamSilent    = "wbMsgUpstreamSilent"

	msgSignInRejected  = "wbMsgSignInRejected"
	msgRenewedRejected = "wbMsgRenewedRejected"
	msgNoAPIKey        = "wbMsgNoAPIKey"
	msgNoRefreshToken  = "wbMsgNoRefreshToken"
	msgNoRenewedToken  = "wbMsgNoRenewedToken"
	msgNotSignedIn     = "wbMsgNotSignedIn"
	msgNoLoginPage     = "wbMsgNoLoginPage"
	msgLoginPageHTTPS  = "wbMsgLoginPageNotHTTPS"
	msgLoginTimeout    = "wbMsgLoginTimeout"
	msgNoLoginToken    = "wbMsgNoLoginToken"

	msgNoModels         = "wbMsgNoModels"
	msgNoChatModels     = "wbMsgNoChatModels"
	msgProxyNotRunning  = "wbMsgProxyNotRunning"
	msgSignInFirst      = "wbMsgSignInFirst"
	msgAccountMissing   = "wbMsgAccountMissing"
	msgLoginExpired     = "wbMsgLoginExpired"
	msgAPIKeyNoCheckin  = "wbMsgAPIKeyNoCheckin"
	msgCheckinInAppOnly = "wbMsgCheckinInAppOnly"
	msgNoUsageAPIKey    = "wbMsgNoUsageAPIKey"
	msgInstructions     = "wbInstructions"
	msgLoginCancelled   = "wbMsgLoginCancelled"
)
