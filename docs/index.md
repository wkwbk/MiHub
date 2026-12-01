---
layout: home

hero:
  name: MiHub
  text: 订阅聚合、算子管道与多客户端转换文档
  tagline: 纯 Go 单二进制（CGO_ENABLED=0）+ 内嵌 Vue 3 + SQLite WAL + Go Worker 节点管控，为人类开发者与 AI Agent 提供双重友好的工程与使用指南
  actions:
    - theme: brand
      text: 快速开始与部署
      link: /guide/getting-started
    - theme: alt
      text: 整体架构与规范
      link: /architecture/overview

features:
  - title: 纯 Go 单二进制全栈交付
    details: mihub-master 通过 go:embed 内嵌 Vue 3 前端静态资源，统一承载 HTTP API、订阅转换、进程内定时任务与 Agent Hub 控制面，开箱即用。
  - title: 多协议解析与多客户端输出
    details: 基于统一节点中间表示 NodeIR 与 7 套客户端生成器，原生支持 Clash/Mihomo、Sing-Box、Surge、Loon、Quantumult X、Egern 与 Shadowrocket。
  - title: 流式算子链与安全表达式 DSL
    details: 支持 filter、rename、dedup、sort 与无 eval 风险的声明式 script DSL 算子链，精确控制节点筛选、地区重命名与协议优先级去重。
  - title: SQLite WAL 持久化与 AI Agent 友好
    details: 基于 modernc.org/sqlite 构建双连接池（单写 + 并发只读）与在线热备；文档构建自动产出 /llms.txt 与页面纯文本 .md 镜像，方便编码助手检索规范。
---
