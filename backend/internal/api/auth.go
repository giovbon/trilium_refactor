package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"trilium-go/internal/model"
	"trilium-go/internal/service"
	"trilium-go/internal/util"
)

func (s *Server) registerAuthRoutes() {
	s.rawRoute(http.MethodGet, "/bootstrap", s.handleBootstrap, false, false)
	s.rawRoute(http.MethodGet, "/login", s.handleLoginPage, false, false)
	s.rawRoute(http.MethodPost, "/login", s.handleLogin, false, false)
	s.rawRoute(http.MethodPost, "/logout", s.handleLogout, true, true)
	s.rawRoute(http.MethodGet, "/set-password", s.handleSetPasswordPage, false, false)
	s.rawRoute(http.MethodPost, "/set-password", s.handleSetPassword, false, false)
	s.rawRoute(http.MethodGet, "/api/health-check", func(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
		return map[string]any{"status": "ok"}, nil
	}, false, false)
}

func (s *Server) handleLoginPage(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	ctx := context.Background()
	if !s.svc.IsPasswordSet(ctx) {
		s.redirect(w, r, ".")
		return handledResult, nil
	}
	s.redirect(w, r, "./?login")
	return handledResult, nil
}

func (s *Server) handleSetPasswordPage(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	ctx := context.Background()
	if s.svc.IsInitialized(ctx) && s.svc.IsPasswordSet(ctx) {
		s.redirect(w, r, "login")
		return handledResult, nil
	}
	s.redirect(w, r, ".")
	return handledResult, nil
}

func (s *Server) handleSetPassword(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	ctx := context.Background()
	if err := r.ParseForm(); err != nil {
		return nil, service.Validation("Invalid form body.")
	}
	password1 := r.FormValue("password1")
	password2 := r.FormValue("password2")
	if err := s.svc.SetPassword(ctx, password1, password2); err != nil {
		return nil, err
	}
	s.redirect(w, r, "login")
	return handledResult, nil
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request, _ *model.Session) (any, error) {
	ctx := context.Background()
	if err := r.ParseForm(); err != nil {
		return nil, service.Validation("Invalid form body.")
	}
	password := r.FormValue("password")
	rememberMe := r.FormValue("rememberMe") == "true" || r.FormValue("rememberMe") == "on" || r.FormValue("rememberMe") == "1"
	if !s.svc.IsPasswordSet(ctx) || !s.svc.VerifyPassword(ctx, password) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"success": false, "factor": "password", "reason": "wrong-password", "waitUntil": nil,
		})
		return handledResult, nil
	}
	// Remove any existing session cookie.
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		if old := s.svc.Authenticate(ctx, cookie.Value); old != nil {
			s.svc.DeleteSession(ctx, old.SessionID)
		}
	}
	session, token, err := s.svc.CreateSession(ctx, "interactive")
	if err != nil {
		return nil, err
	}
	maxAge := 0
	if rememberMe {
		maxAge = int(s.cfg.RememberTTL.Seconds())
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: maxAge,
	})
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookieName, Value: session.CSRFToken, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	s.redirect(w, r, ".")
	return handledResult, nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, session *model.Session) (any, error) {
	if session != nil {
		s.svc.DeleteSession(context.Background(), session.SessionID)
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, MaxAge: -1, Expires: time.Unix(0, 0),
	})
	s.redirect(w, r, "login")
	return handledResult, nil
}

func (s *Server) bootstrapCommon(ctx context.Context, dbInitialized bool) map[string]any {
	assetPath := "assets/v" + s.cfg.AppVersion
	common := map[string]any{
		"assetPath":                   assetPath,
		"dbInitialized":               dbInitialized,
		"currentLocale":               "en",
		"isRtl":                       false,
		"isProtectedSessionAvailable": false,
		"layoutOrientation":           "vertical",
		"headingStyle":                "plain",
		"componentId":                 "",
		"syncInProgress":              false,
		"hasExistingData":             false,
		"setupAuthRequired":           false,
		"setupSecondFactorRequired":   false,
		"setupTargetScreen":           "new-document",
		"iconPacks":                   []any{},
		"iconPackCss":                 "",
		"iconPackGlyphCssUrl":         "api/icon-packs.css",
	}
	if !dbInitialized {
		common["theme"] = "next"
		common["themeCssUrl"] = false
		common["themeUseNextAsBase"] = "next"
		common["appCssNoteIds"] = []string{}
		common["preloadFonts"] = []string{}
		return common
	}
	optionMap, _ := s.svc.GetOptionMap(ctx)
	theme := optionMap["theme"]
	if theme == "" {
		theme = "next"
	}
	themeCssUrl := any(false)
	switch theme {
	case "next":
		themeCssUrl = assetPath + "/stylesheets/theme-next.css"
	case "next-light":
		themeCssUrl = assetPath + "/stylesheets/theme-next-light.css"
	case "next-dark":
		themeCssUrl = assetPath + "/stylesheets/theme-next-dark.css"
	case "dark":
		themeCssUrl = assetPath + "/stylesheets/theme-dark.css"
	case "eink":
		themeCssUrl = assetPath + "/stylesheets/theme-eink.css"
	case "auto":
		themeCssUrl = assetPath + "/stylesheets/theme.css"
	}
	maxID, _ := s.svc.MaxEntityChangeID(ctx)
	docID := optionMap["documentId"]
	common["headingStyle"] = optionMap["headingStyle"]
	if common["headingStyle"] == "" {
		common["headingStyle"] = "plain"
	}
	common["layoutOrientation"] = optionMap["layoutOrientation"]
	if common["layoutOrientation"] == "" {
		common["layoutOrientation"] = "vertical"
	}
	common["maxEntityChangeIdAtLoad"] = maxID
	common["maxEntityChangeSyncIdAtLoad"] = maxID
	common["documentIdHash"] = hashStringForClient(docID)
	common["theme"] = theme
	common["themeBase"] = optionMap["appThemeBase"]
	common["customThemeCssUrl"] = nil
	common["themeCssUrl"] = themeCssUrl
	common["themeUseNextAsBase"] = "next"
	common["appCssNoteIds"] = []string{}
	common["preloadFonts"] = []string{}
	common["fontCss"] = ""
	return common
}

func (s *Server) mergeLegacyBootstrap(r *http.Request, payload map[string]any) map[string]any {
	if s.legacy == nil {
		return payload
	}
	legacy, ok := s.fetchLegacyBootstrap(r, payload["loggedIn"] == true)
	if !ok {
		return payload
	}
	// Fields owned by the Go authentication/session layer.
	authKeys := []string{"dbInitialized", "passwordSet", "loggedIn", "csrfToken", "isElectron", "isDev", "platform", "arch", "device", "TRILIUM_SAFE_MODE", "instanceName", "isMainWindow"}
	goValues := make(map[string]any, len(authKeys))
	for _, key := range authKeys {
		if value, exists := payload[key]; exists {
			goValues[key] = value
		}
	}
	for key, value := range legacy {
		payload[key] = value
	}
	for key, value := range goValues {
		payload[key] = value
	}
	payload["isElectron"] = false
	payload["isDev"] = false
	return payload
}

func (s *Server) fetchLegacyBootstrap(r *http.Request, loggedIn bool) (map[string]any, bool) {
	if s.legacy == nil {
		return nil, false
	}
	target := strings.TrimRight(s.cfg.LegacyBackendURL, "/") + "/bootstrap"
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("x-trilium-go-internal", s.cfg.LegacyBackendToken)
	if loggedIn {
		req.Header.Set("x-trilium-go-authenticated", "true")
	} else {
		req.Header.Set("x-trilium-go-authenticated", "false")
	}
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var result map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, false
	}
	return result, true
}

func hashStringForClient(value string) string {
	if value == "" {
		return ""
	}
	return util.HashBlobID([]byte("trilium:notification-tabs:" + value))
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request, session *model.Session) (any, error) {
	ctx := context.Background()
	view := "desktop"
	if _, ok := r.URL.Query()["print"]; ok {
		view = "print"
	} else {
		if _, ok := r.URL.Query()["mobile"]; ok {
			view = "mobile"
		} else if _, ok := r.URL.Query()["desktop"]; ok {
			view = "desktop"
		} else if c, err := r.Cookie("trilium-device"); err == nil {
			if c.Value == "mobile" || c.Value == "desktop" {
				view = c.Value
			}
		}
	}
	dbInitialized := s.svc.IsInitialized(ctx)
	common := s.bootstrapCommon(ctx, dbInitialized)
	common["baseApiUrl"] = "api/"
	common["appPath"] = "assets/v" + s.cfg.AppVersion + "/src"
	common["isStandalone"] = false
	common["isElectron"] = false
	common["isDev"] = false
	common["platform"] = s.cfg.Platform()
	common["arch"] = "amd64"
	common["triliumVersion"] = s.cfg.AppVersion
	common["device"] = view
	common["TRILIUM_SAFE_MODE"] = false
	common["instanceName"] = s.cfg.InstanceName

	w.Header().Set("Content-Type", "application/json")
	if !dbInitialized {
		common["hasNativeTitleBar"] = false
		common["hasBackgroundEffects"] = false
		common["isMainWindow"] = true
		common["appCssNoteIds"] = []string{}
		return s.mergeLegacyBootstrap(r, common), nil
	}
	if !s.svc.IsPasswordSet(ctx) {
		common["passwordSet"] = false
		common["setPasswordInDesktopApp"] = false
		common["passwordRemoved"] = false
		common["fontCss"] = nil
		common["hasNativeTitleBar"] = false
		common["hasBackgroundEffects"] = false
		common["isMainWindow"] = true
		return s.mergeLegacyBootstrap(r, common), nil
	}
	if session == nil || session.Kind != "interactive" {
		common["loggedIn"] = false
		common["fontCss"] = nil
		common["login"] = map[string]any{
			"ssoEnabled": false, "ssoIssuerName": "", "ssoIssuerIcon": "",
			"totpEnabled": false, "ssoError": nil, "ssoConnectionFailed": false,
		}
		common["hasNativeTitleBar"] = false
		common["hasBackgroundEffects"] = false
		common["isMainWindow"] = true
		return s.mergeLegacyBootstrap(r, common), nil
	}

	// Refresh the CSRF cookie to match this session.
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookieName, Value: session.CSRFToken, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	options, err := s.svc.OptionsForAPI(ctx)
	if err != nil {
		return nil, err
	}
	common["dbInitialized"] = true
	common["passwordSet"] = true
	common["loggedIn"] = true
	common["csrfToken"] = session.CSRFToken
	common["oauthJustEnrolled"] = false
	common["oauthConnectionFailed"] = false
	common["options"] = options
	common["isCpuArchMismatch"] = false
	common["hasNativeTitleBar"] = false
	common["hasBackgroundEffects"] = false
	extraWindow := r.URL.Query().Get("extraWindow") != ""
	common["isMainWindow"] = view == "mobile" || !extraWindow
	return s.mergeLegacyBootstrap(r, common), nil
}

// setSessionContext is kept for handlers that need the session from context.
func sessionFromContext(r *http.Request) *model.Session {
	if session, ok := r.Context().Value(sessionContextKey).(*model.Session); ok {
		return session
	}
	return nil
}

var _ = strings.TrimSpace
