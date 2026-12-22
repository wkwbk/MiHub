<div align="center">

<img src="web/public/logo.png" width="76" alt="MiHub" />

# MiHub

**一站式个人与小团队代理订阅管理、多客户端转换与自建节点控制面板**

[![Release](https://img.shields.io/github/v/release/wkwbk/MiHub?label=Release&color=6366f1)](https://github.com/wkwbk/MiHub/releases)
[![License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)
[![Platforms](https://img.shields.io/badge/Platform-Windows%20%7C%20macOS%20%7C%20Linux-4b5563.svg)](https://github.com/wkwbk/MiHub/releases)

[界面预览](#界面预览) • [核心亮点](#核心亮点) • [支持的客户端与协议](#支持的客户端与协议) • [适合哪些人使用？](#适合哪些人使用) • [下载与使用文档](#下载与使用文档)

</div>

---

MiHub 帮你把多个机场订阅、手动收集的节点以及多台自建服务器，统一收进一个清爽好用的中文面板里管理。无论是自己跨设备切换，还是分享给家人朋友使用，只需要**一条订阅链接**就能自动适配常见客户端格式，省去反复手动导入和整理配置的麻烦。

## 界面预览

<div align="center">

![MiHub 仪表盘总览（深色 / 浅色双主题）](images/dashboard.png)

<sub>仪表盘总览 · 一眼掌握剩余流量、节点数量、订阅健康度与快捷订阅链接</sub>

</div>

| 自建节点监控与管理 | 用户管理与订阅分享 |
|:---:|:---:|
| ![自建节点监控与管理](images/agents.png) | ![用户管理与订阅分享](images/members.png) |
| **外部节点与兼容性一览** | **订阅访问数据大屏** |
| ![外部节点与兼容性一览](images/sources.png) | ![订阅访问数据大屏](images/analytics.png) |

## 核心亮点

- **多源节点一站聚合**：同时管理多家机场订阅与独立节点，集中查看剩余流量、已用比例和到期时间；支持标签分类、搜索筛选、延迟检测与手动排序，告别链接散落各处的烦恼。
- **一条链接适配主流客户端**：把机场订阅、独立节点与自建节点自由组合成不同「订阅组」，导入时自动识别客户端类型并下发对应配置，还会自动过滤当前客户端不支持的节点与空分组。
- **可视化节点整理与分流规则**：无需手改配置文件，即可在界面里按地区或协议筛选、批量重命名、智能去重、排序，并按需套用分流规则模板，让不同场景各有专属订阅。
- **图形化管理自建节点**：将分布在不同地区的服务器集中接入同一面板，实时查看 CPU、内存、磁盘、网速与在线连接数变化；支持可视化添加节点协议、同步域名解析与自动续期证书。
- **灵活可控的成员分享**：为家人、朋友或不同设备创建独立用户与专属订阅链接，按需设置流量额度、重置日期、有效期、同时在线设备上限与独立订阅门户页，也可生成二维码或短链方便扫码导入。
- **个性外观与安心防护**：内置浅色、深色、跟随系统与 DIY 自定义主题，支持中英文双语切换；提供两步验证（2FA）、隐藏后台入口、防浏览器直连、云端自动备份与 Telegram 消息提醒。
- **服务端与桌面端双形态**：既可以长期运行在自己的服务器上随时远程管理，也提供 Windows、macOS、Linux 原生桌面客户端，按个人习惯自由选择。

## 支持的客户端与协议

**常用客户端**

- **Clash / Mihomo**（如 Clash Verge、Mihomo Party 等）
- **Sing-Box**
- **Shadowrocket**（小火箭）
- **Surge**
- **Loon**
- **Quantumult X**
- **Egern**
- **V2rayN / V2rayNG** 及 **Base64 通用订阅格式**

**常见节点协议**

涵盖 VLESS（含 REALITY / XHTTP）、Trojan、VMess、Shadowsocks / SS2022、ShadowsocksR、Hysteria / Hysteria2、TUIC、AnyTLS、WireGuard、Snell、SOCKS5、HTTP / HTTPS、NaiveProxy、Mieru 等主流协议。面板内置节点兼容性提示，完整支持情况可查看 [协议与客户端兼容一览](docs/guide/protocols-and-compatibility.md)。

## 适合哪些人使用？

- **多机场 / 多节点玩家**：不想在手机、电脑、平板上反复粘贴一堆订阅链接，希望合并去重、统一整理后再一次导入。
- **多台自建服务器用户**：希望用直观的图形界面同时查看多台服务器状态、创建节点协议、自动续期证书，而不是天天敲命令。
- **家庭与小团队管理者**：想给每位成员或每台设备分配独立的订阅地址、流量额度和到期时间，随时了解使用情况与在线状态。

## 下载与使用文档

如需下载安装、部署到服务器或了解进阶用法，请查阅以下文档：

- **下载版本**：[GitHub Releases](https://github.com/wkwbk/MiHub/releases)（获取桌面客户端与服务端安装包）
- **安装与部署**：[快速开始与部署指南](docs/guide/getting-started.md) • [部署脚本与模板说明](deploy/README.md)
- **日常使用**
  - [节点、订阅与订阅组管理](docs/guide/nodes-and-profiles.md)
  - [订阅聚合与节点整理规则](docs/guide/subscription-and-operators.md) • [规则模板、DNS 与链式代理](docs/guide/templates-and-rules.md)
  - [协议与客户端兼容一览](docs/guide/protocols-and-compatibility.md)
  - [公开分享页、短链与安全防护](docs/guide/public-page-and-security.md)
  - [云端备份与 Telegram 通知](docs/guide/webdav-and-telegram.md)
  - [常见问题与排障指南](docs/guide/faq-and-troubleshooting.md)

<sub>开发者与贡献者请参阅 [贡献指南](CONTRIBUTING.md) 与 [架构设计文档](docs/architecture/overview.md)。</sub>

## 开源协议

本项目基于 MIT License 开源，详见 [LICENSE](LICENSE)。
