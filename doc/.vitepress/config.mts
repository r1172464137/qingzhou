import { defineConfigWithTheme, type DefaultTheme } from "vitepress";
import { readFileSync } from "node:fs";

const changelog = readFileSync(new URL("../changelog.md", import.meta.url), "utf8");
const release = changelog.match(/^## (\d+\.\d+\.\d+)\r?$/m)![1];

export default defineConfigWithTheme<DefaultTheme.Config & { release: string }>({
  lang: "zh-CN",
  title: "青舟 · Qingzhou",
  description: "小团队的节点与订阅管理面板",
  base: "/qingzhou/",
  cleanUrls: true,
  lastUpdated: true,
  head: [["link", { rel: "icon", type: "image/png", href: "/qingzhou/logo.png" }]],
  themeConfig: {
    release,
    logo: "/logo.png",
    siteTitle: "青舟",
    nav: [
      { text: "使用指南", link: "/guide/install" },
      { text: "在线演示", link: "https://r1172464137.github.io/qingzhou/demo/" },
      { text: "更新日志", link: "/changelog" },
      { text: "下载", link: "https://github.com/r1172464137/qingzhou/releases" },
    ],
    sidebar: [
      {
        text: "开始",
        items: [
          { text: "快速上手", link: "/guide/install" },
          { text: "开通第一条订阅", link: "/guide/getting-started" },
          { text: "基本概念", link: "/guide/concepts" },
          { text: "升级与版本", link: "/guide/upgrade" },
        ],
      },
      { text: "仪表盘", link: "/guide/dashboard" },
      {
        text: "服务器管理",
        items: [
          { text: "接入 Agent", link: "/guide/agent" },
          { text: "内核与协议", link: "/guide/kernels" },
          { text: "面板共享", link: "/guide/panel-sharing" },
          { text: "延迟与回程", link: "/guide/latency" },
        ],
      },
      {
        text: "节点管理",
        items: [
          { text: "新建入站", link: "/guide/nodes" },
          { text: "导入节点", link: "/guide/import" },
          { text: "节点分流与链式出站", link: "/guide/routing" },
          { text: "对接中转", link: "/guide/relay" },
          { text: "隧道与转发规则", link: "/guide/forward" },
        ],
      },
      { text: "策略管理", link: "/guide/policies" },
      {
        text: "订阅管理",
        items: [
          { text: "订阅与客户端", link: "/guide/subscription" },
          { text: "节点组与订阅源", link: "/guide/subscription-sources" },
          { text: "筛选、命名与脚本", link: "/guide/subscription-nodes" },
          { text: "客户端规则与链式代理", link: "/guide/subscription-rules" },
          { text: "订阅模板", link: "/guide/subscription-templates" },
        ],
      },
      { text: "用户管理", link: "/guide/subscription-users" },
      { text: "统计", link: "/guide/statistics" },
      {
        text: "系统设置",
        items: [
          { text: "通知", link: "/guide/notify" },
          { text: "状态页", link: "/guide/status-page" },
          { text: "状态页主题开发", link: "/guide/status-theme-dev" },
          { text: "备份与恢复", link: "/guide/backup" },
          { text: "PostgreSQL", link: "/guide/postgresql" },
        ],
      },
      {
        text: "账号与登录",
        items: [
          { text: "通行证密钥登录", link: "/guide/passkey" },
          { text: "GitHub 登录", link: "/guide/github-login" },
        ],
      },
      {
        text: "帮助",
        items: [
          { text: "常见问题", link: "/guide/faq" },
          { text: "青舟 API 技能", link: "/ai-skill" },
          { text: "在线演示", link: "https://r1172464137.github.io/qingzhou/demo/" },
          { text: "更新日志", link: "/changelog" },
        ],
      },
    ],
    socialLinks: [
      { icon: "github", link: "https://github.com/r1172464137/qingzhou" },
    ],
    search: {
      provider: "local",
      options: {
        translations: {
          button: { buttonText: "搜索", buttonAriaLabel: "搜索青舟文档" },
          modal: {
            displayDetails: "显示详情",
            resetButtonTitle: "清空搜索",
            backButtonTitle: "返回",
            noResultsText: "没有找到相关内容",
            footer: { selectText: "打开", navigateText: "切换", closeText: "关闭" },
          },
        },
      },
    },
    outline: { level: [2, 3], label: "本页目录" },
    docFooter: { prev: "上一页", next: "下一页" },
    lastUpdated: { text: "最后更新" },
    returnToTopLabel: "回到顶部",
    sidebarMenuLabel: "菜单",
    darkModeSwitchLabel: "外观",
    footer: {
      message: "基于 GPLv3 发布 · 仅供学习研究使用",
    },
  },
});
