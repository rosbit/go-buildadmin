// Package mail 提供最小的 SMTP 发信能力，供「系统配置 → 邮件 → 发送测试邮件」使用。
//
// 支持两种加密方式（对齐 PHP PHPMailer 的配置项）：
//   - SSL：465 端口，直接 TLS 握手（SMTPS）
//   - TLS：587 端口，先明文连接再 STARTTLS
package mail

import (
	"crypto/tls"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Config 是一次发信所需的 SMTP 参数。
type Config struct {
	Host       string // smtp 服务器
	Port       int    // 端口
	User       string // 账号
	Pass       string // 密码/授权码
	Encryption string // SSL | TLS
	From       string // 发件邮箱
	FromName   string // 发件人显示名（可空）
}

// Send 发送一封 HTML 邮件。收件人 to 支持逗号分隔多个地址。
func Send(cfg Config, to, subject, htmlBody string) error {
	if cfg.Host == "" || cfg.Port == 0 {
		return fmt.Errorf("SMTP 服务器或端口未配置")
	}
	if cfg.From == "" {
		return fmt.Errorf("发件邮箱未配置")
	}
	recipients := splitAddrs(to)
	if len(recipients) == 0 {
		return fmt.Errorf("收件邮箱不能为空")
	}

	addr := net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port))
	tlsCfg := &tls.Config{ServerName: cfg.Host, MinVersion: tls.VersionTLS12}

	var client *smtp.Client
	var err error
	if strings.EqualFold(cfg.Encryption, "SSL") || cfg.Port == 465 {
		conn, derr := tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", addr, tlsCfg)
		if derr != nil {
			return fmt.Errorf("连接 SMTP(SSL) 失败: %w", derr)
		}
		client, err = smtp.NewClient(conn, cfg.Host)
	} else {
		var conn net.Conn
		conn, err = net.DialTimeout("tcp", addr, 10*time.Second)
		if err != nil {
			return fmt.Errorf("连接 SMTP 失败: %w", err)
		}
		client, err = smtp.NewClient(conn, cfg.Host)
		if err == nil {
			if ok, _ := client.Extension("STARTTLS"); ok {
				err = client.StartTLS(tlsCfg)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("建立 SMTP 会话失败: %w", err)
	}
	defer client.Close()

	if cfg.User != "" {
		auth := smtp.PlainAuth("", cfg.User, cfg.Pass, cfg.Host)
		if err = client.Auth(auth); err != nil {
			return fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}
	if err = client.Mail(cfg.From); err != nil {
		return fmt.Errorf("设置发件人失败: %w", err)
	}
	for _, rcpt := range recipients {
		if err = client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("设置收件人失败: %w", err)
		}
	}

	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("准备邮件内容失败: %w", err)
	}
	if _, err = w.Write([]byte(buildMessage(cfg, recipients, subject, htmlBody))); err != nil {
		return fmt.Errorf("写入邮件内容失败: %w", err)
	}
	if err = w.Close(); err != nil {
		return fmt.Errorf("提交邮件失败: %w", err)
	}
	_ = client.Quit()
	return nil
}

func buildMessage(cfg Config, recipients []string, subject, htmlBody string) string {
	var b strings.Builder
	from := cfg.From
	if cfg.FromName != "" {
		from = fmt.Sprintf("%s <%s>", mime.QEncoding.Encode("utf-8", cfg.FromName), cfg.From)
	}
	b.WriteString("From: " + from + "\r\n")
	b.WriteString("To: " + strings.Join(recipients, ", ") + "\r\n")
	b.WriteString("Subject: " + mime.QEncoding.Encode("utf-8", subject) + "\r\n")
	b.WriteString("Date: " + time.Now().Format(time.RFC1123Z) + "\r\n")
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/html; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n")
	b.WriteString("\r\n")
	b.WriteString(htmlBody)
	return b.String()
}

func splitAddrs(s string) []string {
	var out []string
	for _, seg := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' }) {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}
