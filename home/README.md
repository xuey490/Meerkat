# Meerkat 介绍站

Meerkat 服务器集群实时监控平台的独立介绍网站，纯静态 HTML / CSS / JS，零外部依赖，可直接双击打开或部署到任意静态服务器 / Nginx / GitHub Pages。

## 页面

| 文件 | 内容 |
| --- | --- |
| `index.html` | 首页：品牌主视觉、核心能力、真实控制台截图切换、架构数据流、快速部署入口 |
| `intro.html` | 产品介绍：产品定位、运维闭环、六大模块、远程运维、适用场景与技术栈 |
| `deploy.html` | 部署指南：Windows / Ubuntu 一键部署、源码开发模式、端口清单、运维命令与 FAQ |
| `docs.html` | 简易文档：速查卡搜索、核心概念、配置、命令、端口、安全、排障与更多文档 |

## 本地预览

```bash
# 在仓库根目录执行，任选其一
python -m http.server 8787 --directory home
# 或
npx serve home -l 8787
```

打开 `http://localhost:8787/`。直接双击 `home/index.html` 也可浏览（页面内均为相对路径）。

## 目录结构

```text
home/
├── index.html / intro.html / deploy.html / docs.html
├── assets/
│   ├── css/style.css      # 全站样式（含响应式与动效）
│   ├── js/main.js         # 导航、Tabs、代码复制、文档搜索、目录高亮、回到顶部
│   └── img/
│       ├── favicon.svg    # 品牌标记与 favicon
│       ├── meerkat.png    # 狐獴吉祥物（来自仓库根目录 logo.png）
│       └── screen-*.png   # 从本地控制台真实截取的界面图
└── README.md
```

## 上线前可调整

- 在线演示地址：搜索 `monitor.phpframe.org`，替换为正式演示地址。
- 仓库地址：搜索 `github.com/xuey490/Meerkat`，如仓库迁移可全局替换。
- 截图：`assets/img/screen-*.png` 取自本地演示环境，数据仅作示例；正式上线可替换为脱敏后的生产截图。
- 页脚版权年份由 `main.js` 自动更新。

## 交互说明

- 顶部导航在移动端折叠为菜单；所有页面均提供右侧「回到顶部」按钮（滚动超过 420px 后出现）。
- 首页「真实界面」支持点击 / 键盘左右方向键切换标签。
- 部署页与文档页代码块支持一键复制。
- 文档页速查卡支持搜索（按 `/` 聚焦，`Esc` 清空），侧边目录随滚动高亮。
- 已适配 `prefers-reduced-motion`，并保留键盘焦点样式与跳到主要内容链接。
