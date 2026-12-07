# NewSzxcn-Email

NewSzxcn-Email 是一个可自建、可管理、带完整 Webmail 与管理后台的开源邮箱系统。

[版本发布](https://github.com/zxyszx/NewSzxcn-Email/releases) · [部署文档](deploy/README.md) · [English](README.en.md)

## 主要功能

| 模块 | 能力 |
| --- | --- |
| Webmail | 收发邮件、草稿、附件、搜索、星标、标签、自定义文件夹、稍后提醒、导入与导出 |
| 邮箱管理 | 多邮箱切换、邮箱申请、暂停收信、账号级与邮箱级转发、外部 IMAP |
| 收信规则 | 多条件匹配、移动、标记、删除、转发、规则排序与应用到已有邮件 |
| 管理后台 | 账号、权限配置、域名、邮箱、转发、全部邮件、发送队列、系统设置 |
| 邮件服务 | Postfix、Dovecot、Rspamd、DKIM、IMAP、POP3、SMTP Submission |
| 安全 | 2FA、Turnstile、权限组、API Token、转发邮箱验证、SSRF 防护 |
| 运维 | Docker 单镜像部署、在线检查更新、页面一键更新、自动备份、命令行回滚 |

## 一键安装

推荐 Debian / Ubuntu，至少 2 核、2 GB 内存。准备好解析到服务器公网 IP 的邮件域名后，通过 SSH 执行：

```bash
curl -fsSL https://raw.githubusercontent.com/zxyszx/NewSzxcn-Email/main/install.sh | sudo bash
```

选择“一键安装”，按提示填写域名和管理员信息，选择访问方式。等待安装完成，打开终端显示的后台地址，配置邮件 DNS 并测试收发。

[查看完整安装步骤](docs/INSTALL.md) · [DNS 与端口要求](deploy/README.md#dns) · [宝塔反代与邮件证书](deploy/README.md#邮件客户端-tls-证书) · [安装后管理](docs/GUIDE.md#更新与运维)

## 更新与回滚

完整加密备份、Telegram 推送和新服务器恢复流程见 [备份与灾难恢复](docs/BACKUP_RESTORE.md)。

### 后台页面更新

超级管理员可点击后台侧栏中的版本号，查看当前版本、最新版本与更新日志。点击“立即更新”后，系统会先在线备份 SQLite 数据库，将当前正常镜像保留为 `rollback-previous`，再拉取新镜像并重启。只有新版本通过健康检查后，才会清理本项目多余的无标签旧镜像；失败时自动恢复上一镜像且不执行清理。

更新服务只在 Docker 内部网络开放，不映射公网端口。普通用户和普通后台权限组无法执行系统更新。CLI、后台更新和回滚共用更新锁，防止并发替换镜像。不会启用可能提前删除回滚镜像的 Watchtower `--cleanup`。

### 命令行更新

```bash
sudo newszxcn-email update
```

命令行更新会保留当前镜像、备份数据库并执行健康检查。旧安装执行一次更新后会自动从 Watchtower 迁移到新的受控更新器。需要回滚时运行：

```bash
sudo newszxcn-email rollback
```

成功更新后正常只保留当前镜像、`rollback-previous` 镜像和更新器镜像。清理范围限定为带项目标签的无标签旧镜像，不会删除其他应用镜像、容器、卷、邮件、数据库、证书、配置或备份。可使用以下命令检查：

```bash
docker system df
docker image ls --filter 'label=org.opencontainers.image.title=NewSzxcn Email all-in-one'
docker image ls --filter 'label=org.opencontainers.image.title=NewSzxcn Email updater'
docker image inspect ghcr.io/zxyszx/newszxcn-email:rollback-previous --format '{{.Id}}'
cd /opt/newszxcn-email && docker compose logs --tail=200 updater
```

常用运维命令：

```bash
sudo newszxcn-email status
sudo newszxcn-email logs
sudo newszxcn-email restart
sudo newszxcn-email certificate
sudo newszxcn-email uninstall
```

`uninstall` 会移除容器和自动生成的 Nginx 配置，但不删除 `/opt/newszxcn-email` 中的配置、证书、数据库与邮件。

## DNS 与端口

至少需要以下 DNS 记录：

| 类型 | 示例 | 用途 |
| --- | --- | --- |
| A / AAAA | `mail.example.com -> 服务器 IP` | 邮件主机与 Webmail |
| MX | `example.com -> mail.example.com` | 接收邮件 |
| SPF TXT | 后台生成 | 声明允许发信的服务器 |
| DKIM TXT | 后台按域名生成 | 邮件签名验证 |
| DMARC TXT | 后台生成建议值 | 发信策略与报告 |

服务器防火墙和云安全组应按需开放：

| 端口 | 协议 | 用途 |
| --- | --- | --- |
| 25 | TCP | SMTP 服务器间收发信 |
| 80 / 443 | TCP | Webmail 与证书签发 |
| 465 / 587 | TCP | 邮件客户端 SMTP 发信 |
| 993 | TCP | IMAP SSL |
| 995 | TCP | POP3 SSL |

## 数据目录

默认部署目录为 `/opt/newszxcn-email`：

```text
/opt/newszxcn-email/
├── .env                 # 环境配置与内部更新令牌
├── docker-compose.yml   # 邮箱主服务与内部更新服务
├── data/                # SQLite、附件和更新前备份
├── mail/                # Maildir 邮件原文
├── dkim/                # DKIM 私钥
└── certs/               # Web、SMTP、IMAP、POP3 共用的 TLS 证书
```

升级和重建容器不会删除这些目录。备份时应同时保存 `data`、`mail`、`dkim`、`certs` 与 `.env`。

## 手动部署（进阶）

普通服务器推荐使用上面的一键安装。需要自行管理 Docker 时，请按 [完整手动部署说明](deploy/README.md#进阶手动部署整合镜像) 操作。

手动部署需要自己设置更新令牌、实际安装目录、域名、管理员密码、HTTPS 反向代理和邮件证书；只复制 `.env.example` 后运行 Compose 会缺少必填配置。

源码构建、分组件部署及证书配置也集中在 [部署说明](deploy/README.md)，避免混用不同安装方式的命令。

## 技术栈

- 后端：Go、Chi、SQLite
- 前端：React、TypeScript、TanStack Query、shadcn/ui、Tailwind CSS
- 邮件：Postfix、Dovecot、Rspamd
- 部署：Docker、Docker Compose、GitHub Actions、GHCR

## 本地开发

```bash
cd apps/api
go run ./cmd/server
```

```bash
cd apps/web
pnpm install
pnpm run dev
```

提交前建议运行：

```bash
cd apps/api && go test ./...
cd apps/web && pnpm run build
```

## 开源协议

[MIT](LICENSE)
