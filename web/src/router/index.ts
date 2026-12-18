import type { App } from "vue";
import { createRouter, createWebHashHistory, type RouteRecordRaw } from "vue-router";

export const Layout = () => import("@/layouts/index.vue");

// 静态路由
export const constantRoutes: RouteRecordRaw[] = [
  {
    path: "/redirect",
    component: Layout,
    meta: { hidden: true },
    children: [
      {
        path: "/redirect/:path(.*)",
        component: () => import("@/views/redirect.vue"),
      },
    ],
  },

  {
    path: "/login",
    component: () => import("@/views/login/index.vue"),
    meta: { hidden: true },
  },

  // 公开表单分享页（匿名访问，守卫白名单，不套管理端 Layout）
  {
    path: "/f/:formKey",
    name: "FormShare",
    component: () => import("@/views/dynamic-form/share.vue"),
    meta: { hidden: true, title: "表单填写" },
  },

  {
    path: "/",
    name: "/",
    component: Layout,
    redirect: "/dashboard",
    children: [
      {
        path: "dashboard",
        component: () => import("@/views/dashboard/index.vue"),
        // 用于 keep-alive 功能，需要与 SFC 中自动推导或显式声明的组件名称一致
        // 参考文档: https://cn.vuejs.org/guide/built-ins/keep-alive.html#include-exclude
        name: "Dashboard",
        meta: {
          title: "dashboard",
          icon: "homepage",
          affix: true,
          keepAlive: true,
        },
      },
      {
        path: "401",
        component: () => import("@/views/error/401.vue"),
        meta: { hidden: true },
      },
      {
        path: "404",
        component: () => import("@/views/error/404.vue"),
        meta: { hidden: true },
      },
      {
        path: "profile",
        name: "Profile",
        component: () => import("@/views/profile/index.vue"),
        meta: { title: "个人中心", icon: "user", hidden: true },
      },
      {
        path: "profile/notice",
        name: "MyNotice",
        component: () => import("@/views/profile/notice/index.vue"),
        meta: { title: "我的通知", icon: "user", hidden: true },
      },
      {
        path: "/detail/:id(\\d+)",
        name: "DemoDetail",
        component: () => import("@/views/demo/route/detail.vue"),
        meta: { title: "详情页缓存", icon: "user", hidden: true, keepAlive: true },
      },
    ],
  },

  // 详情页作为静态兜底路由，避免动态菜单刷新前访问参数路由时落到 404。
  {
    path: "/monitor/agents/:id",
    name: "MonitorAgentDetailStatic",
    component: Layout,
    meta: { hidden: true, title: "服务器详情" },
    children: [
      {
        path: "",
        name: "MonitorAgentDetailStaticView",
        component: () => import("@/views/monitor/agent-detail/index.vue"),
        meta: { hidden: true, title: "服务器详情" },
      },
    ],
  },
  // 服务器系统管理（进程/网络/端口/磁盘/用户/用户组）：从服务器列表「系统管理」新标签页打开。
  {
    path: "/monitor/agents/:id/system",
    name: "MonitorAgentSystemStatic",
    component: Layout,
    meta: { hidden: true, title: "系统管理" },
    children: [
      {
        path: "",
        name: "MonitorAgentSystem",
        component: () => import("@/views/monitor/agent-system/index.vue"),
        meta: { hidden: true, title: "系统管理" },
      },
    ],
  },
  // 字典数据页作为静态兜底路由：字典管理页用 name=DictItem 携带 dictCode 跳转，
  // 该名称若未注册，router.resolve 会直接抛错并提示「页面跳转失败」。
  // 注意 name 必须挂在子路由上，否则 push 只匹配到 Layout 父路由，页面内容为空。
  {
    path: "/system/dict/item",
    component: Layout,
    meta: { hidden: true, title: "字典数据" },
    children: [
      {
        path: "",
        name: "DictItem",
        component: () => import("@/views/system/dict/dict-item.vue"),
        meta: { hidden: true, title: "字典数据" },
      },
    ],
  },
  // SSH 终端 / RDP 远程桌面 / 会话审计：从服务器列表按钮跳转，不在左侧菜单显示。
  {
    path: "/monitor/terminal/:id",
    component: Layout,
    meta: { hidden: true, title: "SSH 终端" },
    children: [
      {
        path: "",
        name: "MonitorTerminal",
        component: () => import("@/views/monitor/terminal/index.vue"),
        meta: { hidden: true, title: "SSH 终端" },
      },
    ],
  },
  {
    path: "/monitor/rdp/:id",
    component: Layout,
    meta: { hidden: true, title: "远程桌面" },
    children: [
      {
        path: "",
        name: "MonitorRdp",
        component: () => import("@/views/monitor/rdp/index.vue"),
        // 不设 keepAlive：远程桌面是长连接会话，缓存会留下已断开的画面与失效的 socket 引用。
        meta: { hidden: true, title: "远程桌面" },
      },
    ],
  },
  // 旧「远程桌面会话」路由已合并进「会话审计」，保留重定向以兼容旧书签
  {
    path: "/monitor/rdp-sessions",
    redirect: "/monitor/audit",
    meta: { hidden: true },
  },
];

/**
 * 创建路由
 */
const router = createRouter({
  history: createWebHashHistory(),
  routes: constantRoutes,
  // 刷新时，滚动条位置还原
  scrollBehavior: () => ({ left: 0, top: 0 }),
});

// 全局注册 router
export function setupRouter(app: App<Element>) {
  app.use(router);
}

export default router;
