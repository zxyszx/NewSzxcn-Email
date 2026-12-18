package app

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

func smtpRelayProviders(cfg Config) []string {
	raw := strings.TrimSpace(cfg.SMTPRelayProviders)
	if raw == "" {
		return []string{"all"}
	} // Existing installations retain global SMTP behavior.
	if raw == "none" {
		return []string{}
	}
	return strings.Split(raw, ",")
}

func smtpDirectConfig(cfg Config) Config {
	cfg.SMTPHost = strings.TrimSpace(cfg.SMTPDirectHost)
	if cfg.SMTPHost == "" {
		cfg.SMTPHost = "127.0.0.1"
	}
	cfg.SMTPPort = strings.TrimSpace(cfg.SMTPDirectPort)
	if cfg.SMTPPort == "" {
		cfg.SMTPPort = "25"
	}
	cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPRequireTLS = "", "", false
	return cfg
}

func normalizeSMTPRoutingConfig(cfg *Config) error {
	seen := map[string]bool{}
	providers := []string{}
	for _, value := range smtpRelayProviders(*cfg) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "all" && value != "custom" && !smtpProviderExists(value) {
			return errors.New("不支持的收件邮箱厂商")
		}
		if !seen[value] {
			providers = append(providers, value)
			seen[value] = true
		}
	}
	if seen["all"] {
		providers = []string{"all"}
	}
	cfg.SMTPRelayProviders = strings.Join(providers, ",")
	if len(providers) == 0 {
		cfg.SMTPRelayProviders = "none"
	}
	domains := []string{}
	for _, value := range strings.FieldsFunc(cfg.SMTPRelayDomains, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' || r == ';' || r == ' ' }) {
		domain, err := idna.Lookup.ToASCII(strings.TrimSuffix(strings.ToLower(value), "."))
		if err != nil || len(domain) > 253 || !strings.Contains(domain, ".") || net.ParseIP(domain) != nil {
			return errors.New("自定义收件域名无效，请填写完整域名")
		}
		for _, label := range strings.Split(domain, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return errors.New("自定义收件域名无效")
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					return errors.New("自定义收件域名无效")
				}
			}
		}
		domains = append(domains, domain)
	}
	cfg.SMTPRelayDomains = strings.Join(dedupeStrings(domains), ",")
	if seen["custom"] && !seen["all"] && len(domains) == 0 {
		return errors.New("请选择自定义收件域名")
	}
	direct := smtpDirectConfig(*cfg)
	port, err := strconv.Atoi(direct.SMTPPort)
	if err != nil || port < 1 || port > 65535 {
		return errors.New("直发端口必须为 1–65535")
	}
	if strings.ContainsAny(direct.SMTPHost, "\r\n/ ") {
		return errors.New("直发主机无效")
	}
	cfg.SMTPDirectHost, cfg.SMTPDirectPort = direct.SMTPHost, direct.SMTPPort
	return nil
}

func dedupeStrings(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		if !seen[value] {
			out = append(out, value)
			seen[value] = true
		}
	}
	return out
}

// One public catalog supplies both backend recognition and frontend options.
//
//go:embed smtp_providers.json
var smtpProviderFiles embed.FS

type smtpProviderDefinition struct {
	Key        string   `json:"key"`
	Label      string   `json:"label"`
	Domains    []string `json:"domains"`
	MXSuffixes []string `json:"mxSuffixes"`
}

var smtpProviderCatalog = func() []smtpProviderDefinition {
	data, err := smtpProviderFiles.ReadFile("smtp_providers.json")
	if err != nil {
		panic(err)
	}
	var providers []smtpProviderDefinition
	if err = json.Unmarshal(data, &providers); err != nil {
		panic(err)
	}
	return providers
}()

func smtpProviderExists(key string) bool {
	for _, provider := range smtpProviderCatalog {
		if provider.Key == key {
			return true
		}
	}
	return false
}

// Exact domain boundaries avoid matching lookalikes such as outlook.com.attacker.test.
func smtpProviderForDomain(domain string) string {
	for _, provider := range smtpProviderCatalog {
		for _, match := range provider.Domains {
			if domain == match {
				return provider.Key
			}
		}
	}
	return ""
}

func smtpProviderForMX(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, provider := range smtpProviderCatalog {
		for _, suffix := range provider.MXSuffixes {
			if host == suffix || strings.HasSuffix(host, "."+suffix) {
				return provider.Key
			}
		}
	}
	return ""
}

func (a *App) smtpRecipientUsesRelay(ctx context.Context, cfg Config, recipient string) (bool, error) {
	selected := map[string]bool{}
	for _, provider := range smtpRelayProviders(cfg) {
		selected[provider] = true
	}
	if selected["all"] {
		return true, nil
	}
	if len(selected) == 0 || selected["none"] {
		return false, nil
	}
	at := strings.LastIndexByte(recipient, '@')
	if at < 0 {
		return false, errors.New("invalid recipient address")
	}
	domain, err := idna.Lookup.ToASCII(strings.ToLower(strings.TrimSuffix(recipient[at+1:], ".")))
	if err != nil {
		return false, errors.New("invalid recipient domain")
	}
	if selected["custom"] {
		for _, match := range strings.Split(cfg.SMTPRelayDomains, ",") {
			if domain == match {
				return true, nil
			}
		}
	}
	if provider := smtpProviderForDomain(domain); provider != "" {
		return selected[provider], nil
	}
	if len(selected) == 1 && selected["custom"] {
		return false, nil
	}
	lookup := a.lookupMX
	if lookup == nil {
		lookup = net.DefaultResolver.LookupMX
	}
	lookupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	records, err := lookup(lookupCtx, domain)
	if err != nil {
		return false, errors.New("无法识别收件域名的邮件厂商，请稍后重试")
	}
	// All MX records must belong to the same provider; mixed hosting uses the direct route.
	provider := ""
	for _, record := range records {
		p := smtpProviderForMX(record.Host)
		if p == "" || provider != "" && provider != p {
			return false, nil
		}
		provider = p
	}
	return selected[provider], nil
}

// The queue, preview and test send must use the same decision, including local mail.
func (a *App) routeSMTPRecipient(ctx context.Context, cfg Config, recipient string) (string, error) {
	if !cfg.SMTPSplit {
		switch cfg.SMTPRelayProviders {
		case "all", "":
			if name, _ := smtpRouteName(cfg, false); name == "local" {
				return "local", nil
			}
			return "global", nil
		case "none":
			return "direct", nil
		}
	}
	var local int
	if err := a.db.QueryRowContext(ctx, "SELECT COUNT(1) FROM domains WHERE lower(name)=lower(?) AND status='active'", domainPart(recipient)).Scan(&local); err != nil {
		return "", errors.New("无法检查本站域名，请稍后重试")
	}
	if local > 0 {
		return "direct", nil
	}
	if !cfg.SMTPSplit || cfg.SMTPRelayEnabled {
		match, err := a.smtpRecipientUsesRelay(ctx, cfg, recipient)
		if err != nil {
			return "", err
		}
		if match {
			return "relay", nil
		}
	}
	if cfg.SMTPSplit && cfg.SMTPEnabled {
		return "smtp", nil
	}
	return "direct", nil
}

func smtpRelayConfig(cfg Config) Config {
	if cfg.SMTPSplit {
		cfg.SMTPHost, cfg.SMTPPort = cfg.SMTPRelayHost, cfg.SMTPRelayPort
		cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPRequireTLS = cfg.SMTPRelayUsername, cfg.SMTPRelayPassword, cfg.SMTPRelayRequireTLS
	}
	return cfg
}

func smtpRouteConfig(cfg Config, route string) (Config, error) {
	switch route {
	case "direct":
		return smtpDirectConfig(cfg), nil
	case "relay":
		cfg = smtpRelayConfig(cfg)
	case "smtp", "global", "local":
	default:
		return Config{}, errors.New("未知 SMTP 通道")
	}
	_, err := smtpRouteName(cfg, route == "relay")
	return cfg, err
}

// Queue failures are visible to users. SMTP replies may echo credentials or internal addresses.
func smtpFailure(err error) error {
	if err == nil || errors.Is(err, errSMTPUncertain) {
		return err
	}
	var reply *textproto.Error
	if errors.As(err, &reply) {
		switch reply.Code {
		case 530, 534, 535, 538:
			return fmt.Errorf("SMTP %d 认证失败，请检查账号、授权码和 TLS", reply.Code)
		case 503:
			return errors.New("SMTP 503 请检查端口及服务端认证设置")
		default:
			return fmt.Errorf("SMTP %d 服务器拒绝提交", reply.Code)
		}
	}
	if strings.Contains(err.Error(), "STARTTLS") {
		return errors.New("服务器不支持 STARTTLS，请检查端口")
	}
	if strings.Contains(err.Error(), "TLS") || strings.Contains(err.Error(), "tls:") || strings.Contains(err.Error(), "x509:") {
		return errors.New("TLS 握手或证书验证失败")
	}
	return errors.New("无法完成 SMTP 连接或提交，请检查主机、端口及认证设置")
}

func submitSMTPRoute(cfg Config, route, from string, recipients []string, raw []byte) (string, error) {
	primary, err := smtpRouteConfig(cfg, route)
	if err != nil {
		return route, err
	}
	err = smtpFailure(sendSMTPWithConfig(primary, from, recipients, raw))
	if err == nil || errors.Is(err, errSMTPUncertain) {
		return route, err
	}
	if route != "relay" {
		return route, fmt.Errorf("SMTP 提交失败: %w", err)
	}
	if !cfg.SMTPSplit || !cfg.SMTPEnabled {
		return route, fmt.Errorf("中继发送失败，未启用普通 SMTP: %w", err)
	}
	fallback, configErr := smtpRouteConfig(cfg, "smtp")
	if configErr != nil {
		return route, configErr
	}
	if fallbackErr := smtpFailure(sendSMTPWithConfig(fallback, from, recipients, raw)); fallbackErr != nil {
		return "fallback", fmt.Errorf("中继发送失败 (%v)，普通 SMTP 也未成功: %w", err, fallbackErr)
	}
	return "fallback", nil
}

// Reject a selective relay that would simply submit back to the local MTA.
// Do not reject legacy global SMTP installations or a separate local relay port.
func smtpRouteName(cfg Config, relay bool) (string, error) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(cfg.SMTPHost)), ".")
	if host == "" {
		return "", errors.New("请先设置 SMTP 主机")
	}
	direct := smtpDirectConfig(cfg)
	port, err := strconv.Atoi(cfg.SMTPPort)
	if err != nil || port < 1 || port > 65535 {
		return "", errors.New("SMTP 端口无效")
	}
	directPort, _ := strconv.Atoi(direct.SMTPPort)
	ip := net.ParseIP(strings.Trim(host, "[]"))
	local := host == "localhost" || host == "postfix" || ip.IsLoopback() || ip.IsUnspecified()
	same := strings.EqualFold(host, strings.TrimSuffix(direct.SMTPHost, ".")) && port == directPort
	global := !relay
	if (relay || cfg.SMTPSplit) && (local || host == normalizeHostname(cfg.PublicHostname)) && (port == 465 || port == 587) {
		return "", errors.New("不能指向本站的 SMTP 提交端口，请使用独立主机")
	}
	if same || (local && (port == 25 || port == directPort)) || ((relay || cfg.SMTPSplit) && host == normalizeHostname(cfg.PublicHostname) && port == 25) {
		if global && !cfg.SMTPSplit {
			return "local", nil
		}
		if global {
			return "", errors.New("普通 SMTP 不能指向本机直发通道，使用本机直发请关闭普通 SMTP")
		}
		return "", errors.New("已命中中继规则，但中继仍指向本机直发通道。请配置独立的 SMTP 中继，邮件未改走直发")
	}
	if global {
		return "global", nil
	}
	return "relay", nil
}

// Persist successful envelopes so failure of the other route does not resend them.
func (a *App) sendRoutedQueueItem(ctx context.Context, item sendQueueItem, mimeBytes []byte) error {
	cfg := a.config()
	rows, err := a.db.QueryContext(ctx, `SELECT recipient FROM send_queue_recipient_receipts WHERE queue_id=?`, item.ID)
	if err != nil {
		return err
	}
	delivered := map[string]bool{}
	for rows.Next() {
		var recipient string
		if err = rows.Scan(&recipient); err != nil {
			rows.Close()
			return err
		}
		delivered[recipient] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	planCtx, cancelPlan := context.WithTimeout(ctx, 30*time.Second)
	defer cancelPlan()
	groups := map[string][]string{}
	decisions := map[string]string{}
	var failures []error
	for _, recipient := range dedupeEmails(item.Recipients) {
		if delivered[recipient] {
			continue
		}
		domain := domainPart(recipient)
		route, ok := decisions[domain]
		if !ok {
			route, err = a.routeSMTPRecipient(planCtx, cfg, recipient)
			if err != nil {
				// Cache an unresolved decision, but do not block unrelated domains.
				if len(failures) == 0 {
					failures = append(failures, err)
				}
				route = ""
			}
			decisions[domain] = route
		}
		if route != "" {
			groups[route] = append(groups[route], recipient)
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, route := range []string{"direct", "global", "local", "smtp", "relay"} {
		recipients := groups[route]
		if len(recipients) == 0 {
			continue
		}
		if _, err = submitSMTPRoute(cfg, route, item.MailFrom, recipients, mimeBytes); err != nil {
			failures = append(failures, err)
			continue
		}
		tx, err := a.db.BeginTx(ctx, nil)
		if err != nil {
			return errSMTPUncertain
		}
		for _, recipient := range recipients {
			if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO send_queue_recipient_receipts(queue_id,recipient) VALUES(?,?)`, item.ID, recipient); err != nil {
				tx.Rollback()
				return errSMTPUncertain
			}
		}
		if err = tx.Commit(); err != nil {
			return errSMTPUncertain
		}
	}
	return errors.Join(failures...)
}
