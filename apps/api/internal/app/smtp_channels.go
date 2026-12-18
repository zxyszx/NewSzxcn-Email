package app

import (
	"errors"
	"net"
	"strconv"
	"strings"
)

// Interpret the old shared fields in their original role until the first channel save.
func splitSMTPChannels(cfg Config) Config {
	if cfg.SMTPSplit {
		return cfg
	}
	cfg.SMTPRelayPort = "587"
	cfg.SMTPRelayRequireTLS = true
	switch cfg.SMTPRelayProviders {
	case "all", "":
		name, _ := smtpRouteName(cfg, false)
		cfg.SMTPEnabled = name == "global" || cfg.SMTPUsername != "" || cfg.SMTPRequireTLS
		if !cfg.SMTPEnabled && name == "local" {
			cfg.SMTPDirectHost, cfg.SMTPDirectPort = cfg.SMTPHost, cfg.SMTPPort
			cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPRequireTLS = "", "587", true
		}
	case "none":
	default:
		cfg.SMTPRelayEnabled = true
		cfg.SMTPRelayHost, cfg.SMTPRelayPort = cfg.SMTPHost, cfg.SMTPPort
		cfg.SMTPRelayUsername, cfg.SMTPRelayPassword = cfg.SMTPUsername, cfg.SMTPPassword
		cfg.SMTPRelayRequireTLS = cfg.SMTPRequireTLS
		cfg.SMTPHost, cfg.SMTPPort, cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPRequireTLS = "", "587", "", "", true
	}
	cfg.SMTPSplit = true
	return cfg
}

func setSMTPProviders(next *Config, req systemSettingsUpdate) error {
	if req.SMTPRelayProviders != nil {
		for _, provider := range *req.SMTPRelayProviders {
			key := strings.ToLower(strings.TrimSpace(provider))
			if key != "all" && key != "custom" && !smtpProviderExists(key) {
				return errors.New("不支持的收件邮箱厂商")
			}
		}
		next.SMTPRelayProviders = strings.Join(*req.SMTPRelayProviders, ",")
		if len(*req.SMTPRelayProviders) == 0 {
			next.SMTPRelayProviders = "none"
		}
	}
	if req.SMTPRelayDomains != nil {
		next.SMTPRelayDomains = *req.SMTPRelayDomains
	}

	return nil
}

func setSMTPDirect(next *Config, req systemSettingsUpdate) {
	if req.SMTPDirectHost != nil {
		next.SMTPDirectHost = strings.TrimSpace(*req.SMTPDirectHost)
	}
	if req.SMTPDirectPort != nil {
		next.SMTPDirectPort = strings.TrimSpace(*req.SMTPDirectPort)
	}
}

func updateSMTPChannel(next *Config, req systemSettingsUpdate) error {
	relay := req.SMTPSection == "relay"
	before := *next
	enabled, host, port, user, password, tls := req.SMTPEnabled, req.SMTPHost, req.SMTPPort, req.SMTPUsername, req.SMTPPassword, req.SMTPRequireTLS
	if relay {
		before = smtpRelayConfig(before)
		enabled, host, port, user, password, tls = req.SMTPRelayEnabled, req.SMTPRelayHost, req.SMTPRelayPort, req.SMTPRelayUsername, req.SMTPRelayPassword, req.SMTPRelayRequireTLS
		next.SMTPRelayEnabled = enabled
		if enabled {
			if err := setSMTPProviders(next, req); err != nil {
				return err
			}
			if req.SMTPRelayProviders == nil || len(*req.SMTPRelayProviders) == 0 {
				return errors.New("请至少选择一个收件厂商或域名")
			}
		}
	} else {
		next.SMTPEnabled = enabled
		setSMTPDirect(next, req)
	}
	if err := normalizeSMTPRoutingConfig(next); err != nil {
		return err
	}
	if !relay && (before.SMTPDirectHost != next.SMTPDirectHost || before.SMTPDirectPort != next.SMTPDirectPort) {
		if next.SMTPDirectPort == "465" || next.SMTPDirectPort == "587" {
			return errors.New("本机直发请填写 Postfix 接收端口，不能使用 465 或 587 提交端口")
		}
		if next.SMTPRelayEnabled {
			if _, err := smtpRouteConfig(*next, "relay"); err != nil {
				return err
			}
		}
	}
	// Disabling never overwrites saved credentials.
	if !enabled {
		return nil
	}
	host, port, user = strings.TrimSpace(host), strings.TrimSpace(port), strings.TrimSpace(user)
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return errors.New("SMTP 端口必须为 1–65535")
	}
	port = strconv.Itoa(n)
	if host == "" || strings.ContainsAny(host, "\\/ @\r\n\t") || strings.Contains(host, ":") && net.ParseIP(host) == nil {
		return errors.New("请填写有效的 SMTP 主机名或 IP 地址")
	}
	if user == "" && password != "" {
		return errors.New("请同时填写 SMTP 用户名")
	}
	if user != "" && password == "" {
		if !strings.EqualFold(before.SMTPHost, host) || before.SMTPPort != port || before.SMTPUsername != user || before.SMTPPassword == "" {
			return errors.New("新建或更改主机、端口、用户名后，请重新填写本通道的密码或授权码")
		}
		password = before.SMTPPassword
	}
	if !tls && (user != "" || n == 465 || n == 587) {
		return errors.New("使用账号认证、465 或 587 端口时请开启 TLS")
	}
	if relay {
		next.SMTPRelayHost, next.SMTPRelayPort, next.SMTPRelayUsername, next.SMTPRelayPassword, next.SMTPRelayRequireTLS = host, port, user, password, tls
	} else {
		next.SMTPHost, next.SMTPPort, next.SMTPUsername, next.SMTPPassword, next.SMTPRequireTLS = host, port, user, password, tls
	}
	if _, err := smtpRouteConfig(*next, req.SMTPSection); err != nil {
		return err
	}
	return nil
}

func smtpConfigured(cfg Config) bool {
	return cfg.SMTPSplit || strings.TrimSpace(cfg.SMTPHost) != ""
}
