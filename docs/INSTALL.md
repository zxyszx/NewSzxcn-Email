# 服务器安装

## 1. 准备服务器和域名

推荐 Debian / Ubuntu，至少 2 核、2 GB 内存。将 `mail.example.com` 解析到服务器公网 IP，并确认云厂商允许 25 端口收发邮件。下面的示例域名请替换成自己的。

[查看 DNS 与端口要求](../deploy/README.md#dns)

## 2. 运行安装命令

通过 SSH 登录服务器，执行：

```bash
curl -fsSL https://raw.githubusercontent.com/zxyszx/NewSzxcn-Email/main/install.sh | sudo bash
```

选择菜单中的“一键安装”，按提示填写：

| 安装提示 | 填写示例 |
| --- | --- |
| 邮件服务器域名 | `mail.example.com` |
| 邮箱地址域名 | `example.com` |
| 管理员邮箱前缀 | `admin`，最终账号为 `admin@example.com` |
| 管理员密码 | 自定义至少 12 位，或回车自动生成 |

新服务器可选自动添加防火墙规则；云安全组需另外放行。[查看必要端口](GUIDE.md#必要端口)

## 3. 选择访问方式

- **新服务器**：选择“自动配置 Nginx + SSL”，确保域名解析正确、80/443 端口开放。
- **已有宝塔或 Nginx**：选择“宝塔/已有 Nginx 反代”，配置 HTTPS 并反代到 `http://127.0.0.1:8088`。[查看反代与邮件证书配置](../deploy/README.md#邮件客户端-tls-证书)
- **临时测试**：选择“仅 HTTP 测试”。

等待终端显示安装完成，保存显示的后台地址、管理员邮箱和密码。

## 4. 登录并测试收发

打开安装完成时显示的后台地址，使用完整管理员邮箱和密码登录。进入域名管理，按照 DNS 页面配置 MX、SPF、DKIM、DMARC，然后测试网页收信和发信。

[查看 DNS 配置步骤](GUIDE.md#1-添加邮件域名) · [邮件客户端证书](../deploy/README.md#邮件客户端-tls-证书) · [发信失败排查](../deploy/README.md#smtp-发信排查)

---

[更新与维护](GUIDE.md#更新与运维) · [备份与恢复](BACKUP_RESTORE.md) · [手动部署](../deploy/README.md#进阶手动部署整合镜像) · [后台配置指南](GUIDE.md)
