package auth

import (
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/text/language"
)

func validUILocale(value string) bool {
	return value == "en" || value == "zh-CN"
}

func localeCookieName(c client) string {
	return "sonaops_locale_" + strings.TrimPrefix(c.ID, "sonaops-")
}

func saveWorkspaceLocale(w http.ResponseWriter, c client, locale string) {
	http.SetCookie(w, &http.Cookie{
		Name: localeCookieName(c), Value: locale, Path: "/", MaxAge: 31536000,
		SameSite: http.SameSiteLaxMode, Secure: strings.HasPrefix(c.Origin, "https:"),
	})
}

// ui_locales is an ordered, space-separated list of BCP 47 language tags.
func requestedUILocale(value string) string {
	for _, candidate := range strings.Fields(value) {
		tag, err := language.Parse(candidate)
		if err == nil {
			if locale := supportedUILanguage(tag); locale != "" {
				return locale
			}
		}
	}
	return ""
}

func preferredUILocale(r *http.Request, c client, requestLocale string) string {
	if validUILocale(requestLocale) {
		return requestLocale
	}
	saved := cookieValue(r, localeCookieName(c))
	if validUILocale(saved) {
		return saved
	}
	return ""
}

func browserUILocale(r *http.Request) string {
	tags, _, _ := language.ParseAcceptLanguage(r.Header.Get("Accept-Language"))
	for _, tag := range tags {
		if locale := supportedUILanguage(tag); locale != "" {
			return locale
		}
	}
	return "en"
}

func supportedUILanguage(tag language.Tag) string {
	base, _ := tag.Base()
	switch base.String() {
	case "en":
		return "en"
	case "zh":
		return "zh-CN"
	default:
		return ""
	}
}

const (
	signInExpired            = "signInExpired"
	signInUnavailable        = "signInUnavailable"
	temporaryPasswordExpired = "temporaryPasswordExpired"
	passwordUnchanged        = "passwordUnchanged"
	invalidSignIn            = "invalidSignIn"
	signInRateLimited        = "signInRateLimited"
)

type loginTranslation struct {
	En   string `json:"en"`
	ZhCN string `json:"zh-CN"`
}

var loginMessages = map[string]loginTranslation{
	"language":               {"Language", "语言"},
	"switchToLightTheme":     {"Switch to light theme", "切换到亮色主题"},
	"switchToDarkTheme":      {"Switch to dark theme", "切换到暗色主题"},
	"signIn":                 {"Sign in", "登录"},
	"adminConsole":           {"Admin Console", "管理控制台"},
	"developerPortal":        {"Developer Portal", "开发者门户"},
	"createPassword":         {"Create your password", "设置密码"},
	"accountPassword":        {"Set a password for", "为以下账户设置密码"},
	"portalIntro":            {"Sign in to access your APIs and applications.", "登录后即可访问您的 API 和应用。"},
	"adminIntro":             {"Sign in to manage your API platform.", "登录后即可管理 API 平台。"},
	"accountUpdated":         {"Account updated. Sign in again with your updated credentials.", "账户已更新，请使用更新后的凭据重新登录。"},
	"email":                  {"Email", "邮箱"},
	"password":               {"Password", "密码"},
	"newPassword":            {"New password", "新密码"},
	"show":                   {"Show", "显示"},
	"hide":                   {"Hide", "隐藏"},
	"showPassword":           {"Show password", "显示密码"},
	"hidePassword":           {"Hide password", "隐藏密码"},
	"saveAndSignIn":          {"Save and sign in", "保存并登录"},
	"saving":                 {"Saving…", "正在保存…"},
	"signingIn":              {"Signing in…", "正在登录…"},
	"backToSignIn":           {"Back to sign in", "返回登录"},
	"retry":                  {"Try signing in again", "重新登录"},
	"contactSupport":         {"Contact support", "联系支持"},
	"accessHelp":             {"Need access? Contact your platform administrator.", "如需访问权限，请联系平台管理员。"},
	signInExpired:            {"Your sign-in session expired. Sign in again.", "登录会话已过期，请重新登录。"},
	signInUnavailable:        {"Sign-in is temporarily unavailable. Try again.", "登录暂时不可用，请重试。"},
	temporaryPasswordExpired: {"Your temporary password expired. Contact your administrator for a new one.", "临时密码已过期，请联系管理员获取新密码。"},
	passwordUnchanged:        {"Choose a password different from your temporary password.", "请设置一个与临时密码不同的密码。"},
	invalidSignIn:            {"Incorrect email or password.", "邮箱或密码不正确。"},
	signInRateLimited:        {"Too many attempts. Try again in a minute.", "尝试次数过多，请一分钟后重试。"},
	"passwordTooLong":        {errPasswordTooLong.Error(), "密码过长，请缩短后重试。"},
	"invalidPassword":        {errPasswordInvalid.Error(), "请输入有效的密码。"},
	"passwordTooShort":       {errPasswordTooShort.Error(), fmt.Sprintf("请至少使用 %d 个字符。", passwordMin)},
	"passwordHint":           {fmt.Sprintf("Use at least %d characters. Spaces are welcome.", passwordMin), fmt.Sprintf("请至少使用 %d 个字符，可以包含空格。", passwordMin)},
}

func passwordValidationMessage(err error) string {
	switch err {
	case errPasswordTooLong:
		return "passwordTooLong"
	case errPasswordTooShort:
		return "passwordTooShort"
	default:
		return "invalidPassword"
	}
}
