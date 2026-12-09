package app

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func (a *App) handleLogin(w http.ResponseWriter, r *http.Request) {
	loginCtx, cancelLogin := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancelLogin()
	r = r.WithContext(loginCtx)
	var req struct {
		LoginName      string `json:"loginName"`
		Email          string `json:"email"`
		Password       string `json:"password"`
		TurnstileToken string `json:"turnstileToken"`
		ChallengeToken string `json:"challengeToken"`
		TwoFactorCode  string `json:"twoFactorCode"`
		RememberDevice bool   `json:"rememberDevice"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if strings.TrimSpace(req.ChallengeToken) != "" {
		rateTargets := challengeRateTargets(req.ChallengeToken, r.RemoteAddr)
		if retryAfter, err := a.checkAuthRateLimit(r.Context(), rateTargets); err != nil {
			respondError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
			return
		} else if retryAfter > 0 {
			respondAuthRateLimited(w, retryAfter)
			return
		}
		challenge, err := a.loginChallengeByToken(r.Context(), req.ChallengeToken)
		if err != nil {
			if retryAfter, recordErr := a.recordAuthFailure(r.Context(), rateTargets); recordErr == nil && retryAfter > 0 {
				respondAuthRateLimited(w, retryAfter)
				return
			}
			respondError(w, http.StatusUnauthorized, "验证已过期，请重新登录")
			return
		}
		user, secret, err := a.loadUserAuthByID(r.Context(), challenge.UserID)
		if err != nil || user.Disabled || !user.TwoFactorEnabled || strings.TrimSpace(secret) == "" {
			a.deleteLoginChallenge(r.Context(), challenge.ID)
			respondError(w, http.StatusUnauthorized, "验证已过期，请重新登录")
			return
		}
		if !verifyTOTP(secret, req.TwoFactorCode, a.now().UTC()) {
			ok, consumeErr := a.consumeTwoFactorRecoveryCode(r.Context(), user.ID, req.TwoFactorCode)
			if consumeErr != nil || !ok {
				retryAfter, recordErr := a.recordAuthFailure(r.Context(), rateTargets)
				if recordErr != nil {
					respondError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
					return
				}
				if retryAfter > 0 {
					a.deleteLoginChallenge(r.Context(), challenge.ID)
					respondAuthRateLimited(w, retryAfter)
					return
				}
				respondError(w, http.StatusUnauthorized, "验证码或恢复码错误")
				return
			}
		}
		a.deleteLoginChallenge(r.Context(), challenge.ID)
		a.clearAuthRateLimits(r.Context(), rateTargets...)
		if err := a.issueLoginSession(w, r, user.ID, req.RememberDevice); err != nil {
			respondError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
			return
		}
		respondJSON(w, http.StatusOK, map[string]any{"user": user})
		return
	}
	loginInput := strings.TrimSpace(req.Email)
	if loginInput == "" {
		loginInput = strings.TrimSpace(req.LoginName)
	}
	rateTargets := loginRateTargets(loginInput, r.RemoteAddr)
	if retryAfter, err := a.checkAuthRateLimit(r.Context(), rateTargets); err != nil {
		respondError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	} else if retryAfter > 0 {
		respondAuthRateLimited(w, retryAfter)
		return
	}
	if err := a.verifyTurnstile(r.Context(), req.TurnstileToken, r.RemoteAddr); err != nil {
		_, _ = a.recordAuthFailure(r.Context(), rateTargets[:1])
		respondError(w, http.StatusUnauthorized, "人机验证失败，请重试")
		return
	}
	emailInput := req.Email
	if strings.TrimSpace(emailInput) == "" && strings.Contains(strings.TrimSpace(req.LoginName), "@") {
		emailInput = req.LoginName
	}
	email, err := cleanPrimaryEmail(emailInput)
	if err != nil {
		if retryAfter, recordErr := a.recordAuthFailure(r.Context(), rateTargets); recordErr == nil && retryAfter > 0 {
			respondAuthRateLimited(w, retryAfter)
			return
		}
		respondError(w, http.StatusUnauthorized, "账号或密码错误")
		return
	}
	lookupCtx, cancelLookup := context.WithTimeout(r.Context(), 5*time.Second)
	user, passwordHash, err := a.userByEmail(lookupCtx, email)
	cancelLookup()
	if err != nil && !invalidAuthentication(err) {
		a.authenticationUnavailable(w, "login", err)
		return
	}
	if err != nil || user.Disabled {
		if retryAfter, recordErr := a.recordAuthFailure(r.Context(), rateTargets); recordErr == nil && retryAfter > 0 {
			respondAuthRateLimited(w, retryAfter)
			return
		}
		respondError(w, http.StatusUnauthorized, "账号或密码错误")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)); err != nil {
		if retryAfter, recordErr := a.recordAuthFailure(r.Context(), rateTargets); recordErr == nil && retryAfter > 0 {
			respondAuthRateLimited(w, retryAfter)
			return
		}
		respondError(w, http.StatusUnauthorized, "账号或密码错误")
		return
	}
	if len(rateTargets) > 1 {
		a.clearAuthRateLimits(r.Context(), rateTargets[1])
	}
	if a.config().TwoFactorEnabled && user.TwoFactorEnabled {
		challengeToken, err := a.createLoginChallenge(r.Context(), user.ID)
		if err != nil {
			respondError(w, http.StatusInternalServerError, "验证码生成失败，请稍后重试")
			return
		}
		respondJSON(w, http.StatusOK, map[string]any{"twoFactorRequired": true, "challengeToken": challengeToken})
		return
	}
	if err := a.issueLoginSession(w, r, user.ID, req.RememberDevice); err != nil {
		respondError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (a *App) handleRegister(w http.ResponseWriter, r *http.Request) {
	if !a.config().OpenRegistration {
		respondError(w, http.StatusForbidden, "当前未开放注册")
		return
	}
	var req struct {
		Email          string `json:"email"`
		DisplayName    string `json:"displayName"`
		Password       string `json:"password"`
		TurnstileToken string `json:"turnstileToken"`
		DomainID       string `json:"domainId"`
		LocalPart      string `json:"localPart"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if err := a.verifyTurnstile(r.Context(), req.TurnstileToken, r.RemoteAddr); err != nil {
		respondError(w, http.StatusUnauthorized, "人机验证失败，请重试")
		return
	}
	email, err := cleanPrimaryEmail(req.Email)
	if err != nil {
		badRequest(w, errors.New("邮箱地址无效"))
		return
	}
	if !hasMinimumPasswordLength(req.Password) {
		badRequest(w, errors.New("密码至少需要 6 个字符"))
		return
	}
	if passwordMatchesIdentity(req.Password, email) {
		badRequest(w, errors.New("密码不能与邮箱地址相同"))
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		badRequest(w, errors.New("请输入显示名称"))
		return
	}
	if len([]rune(displayName)) > 80 {
		badRequest(w, errors.New("显示名称不能超过 80 个字符"))
		return
	}
	parts := strings.SplitN(email, "@", 2)
	mailboxLocalPart := normalizeLocalPart(req.LocalPart)
	if mailboxLocalPart == "" {
		mailboxLocalPart = normalizeLocalPart(parts[0])
	}
	mailboxDomainID := strings.TrimSpace(req.DomainID)
	var mailboxDomain string
	if mailboxDomainID != "" {
		err = a.db.QueryRowContext(r.Context(), `SELECT name FROM domains WHERE id=? AND status='active'`, mailboxDomainID).Scan(&mailboxDomain)
	} else {
		err = a.db.QueryRowContext(r.Context(), `SELECT id,name FROM domains WHERE lower(name)=? AND status='active' ORDER BY created_at LIMIT 1`, normalizeDomain(parts[1])).Scan(&mailboxDomainID, &mailboxDomain)
	}
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			badRequest(w, errors.New("所选邮箱域名不可用"))
		} else {
			respondError(w, http.StatusInternalServerError, "注册失败，请稍后重试")
		}
		return
	}
	if mailboxLocalPart == "" || !strings.EqualFold(email, mailboxLocalPart+"@"+normalizeDomain(mailboxDomain)) {
		badRequest(w, errors.New("邮箱地址与所选前缀和域名不一致"))
		return
	}
	for _, item := range parseReservedPrefixes(a.config().ReservedMailboxPrefixes) {
		if item == mailboxLocalPart {
			respondError(w, http.StatusForbidden, "该前缀已被保留，请使用其他前缀")
			return
		}
	}
	if _, _, err := a.userByEmail(r.Context(), email); err == nil {
		respondError(w, http.StatusConflict, "该邮箱已被注册")
		return
	} else if !errors.Is(err, errNotFound) {
		respondError(w, http.StatusInternalServerError, "failed to check user")
		return
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to hash password")
		return
	}
	now := a.now().UTC().Format(time.RFC3339Nano)
	userID := newID("usr")
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "注册失败，请稍后重试")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `INSERT INTO users(id,login_name,email,display_name,role,password_hash,disabled,storage_quota_mb,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?)`, userID, email, email, displayName, "user", string(passwordHash), 0, defaultUserStorageQuotaMB, now, now); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			respondError(w, http.StatusConflict, "该邮箱已被注册")
			return
		}
		respondError(w, http.StatusInternalServerError, "注册失败，请稍后重试")
		return
	}
	if _, err := a.createMailboxWithPasswordHashTx(r.Context(), tx, userID, mailboxDomainID, mailboxLocalPart, displayName, string(passwordHash), defaultUserStorageQuotaMB, "active"); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			respondError(w, http.StatusConflict, "该邮箱已被注册")
		} else {
			respondError(w, http.StatusInternalServerError, "邮箱创建失败，请稍后重试")
		}
		return
	}
	if err := tx.Commit(); err != nil {
		respondError(w, http.StatusInternalServerError, "注册失败，请稍后重试")
		return
	}
	user, err := a.userByID(r.Context(), userID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	if err := a.issueSession(w, r, user.ID); err != nil {
		respondError(w, http.StatusInternalServerError, "登录失败，请稍后重试")
		return
	}
	respondJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (a *App) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(a.config().CookieName); err == nil {
		_, _ = a.db.ExecContext(r.Context(), `DELETE FROM sessions WHERE token_hash=?`, hashToken(cookie.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: a.config().CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	respondJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *App) handleMe(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, map[string]any{"user": currentUser(r)})
}

func (a *App) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user == nil || user.Role != "admin" {
		respondError(w, http.StatusForbidden, "显示名称注册后不可自行修改，如需更换请联系管理员")
		return
	}
	var req struct {
		DisplayName string `json:"displayName"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	displayName := strings.TrimSpace(req.DisplayName)
	if displayName == "" {
		badRequest(w, errors.New("请输入显示名称"))
		return
	}
	if len([]rune(displayName)) > 80 {
		badRequest(w, errors.New("显示名称不能超过 80 个字符"))
		return
	}
	_, err := a.db.ExecContext(r.Context(), `UPDATE users SET display_name=?, updated_at=? WHERE id=?`,
		displayName, a.now().UTC().Format(time.RFC3339Nano), user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to update profile")
		return
	}
	updated, err := a.userByID(r.Context(), user.ID)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load profile")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"user": updated})
}

func (a *App) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var req struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if err := decodeJSON(r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if !hasMinimumPasswordLength(req.NewPassword) {
		badRequest(w, errors.New("新密码至少需要 6 个字符"))
		return
	}
	if passwordMatchesIdentity(req.NewPassword, user.Email, user.LoginName) {
		badRequest(w, errors.New("新密码不能与登录邮箱相同"))
		return
	}
	row := a.db.QueryRowContext(r.Context(), `SELECT password_hash FROM users WHERE id=?`, user.ID)
	var currentHash string
	if err := row.Scan(&currentHash); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to load user")
		return
	}
	if err := bcrypt.CompareHashAndPassword([]byte(currentHash), []byte(req.CurrentPassword)); err != nil {
		respondError(w, http.StatusUnauthorized, "当前密码错误")
		return
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to hash password")
		return
	}
	now := a.now().UTC().Format(time.RFC3339Nano)
	tx, err := a.db.BeginTx(r.Context(), nil)
	if err != nil {
		respondError(w, http.StatusInternalServerError, "failed to start transaction")
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(r.Context(), `UPDATE users SET password_hash=?, updated_at=? WHERE id=?`, string(newHash), now, user.ID); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to update password")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `UPDATE mailboxes SET password_hash=?, updated_at=? WHERE user_id=?`, string(newHash), now, user.ID); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to update mailbox password")
		return
	}
	if _, err := tx.ExecContext(r.Context(), `DELETE FROM sessions WHERE user_id=?`, user.ID); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to revoke sessions")
		return
	}
	if err := tx.Commit(); err != nil {
		respondError(w, http.StatusInternalServerError, "failed to save password")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: a.config().CookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode})
	respondJSON(w, http.StatusOK, map[string]any{"ok": true})
}
