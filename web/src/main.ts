import { createApp } from "vue";
import App from "./App.vue";

import "element-plus/theme-chalk/dark/css-vars.css";
import "@/styles/index.scss";
import "uno.css";
import "animate.css";

import { setupDirective } from "@/directives";
import { setupRouter } from "@/router";
import { setupStore } from "@/stores";
import { setupI18n } from "@/lang";
import { setupFormCreate } from "@/plugins/form-create";
import * as ElementPlusIcons from "@element-plus/icons-vue";
import { setupPermissionGuard } from "@/router/guards/permission";
import { useSse } from "@/utils/sse";
import { useDictStoreHook } from "@/stores/dict";
import { setupGlobalErrorReporting, setupErrorReport } from "@/utils/errorReport";

const app = createApp(App);

// 全局错误收集（P2-5）：Vue errorHandler + unhandledrejection。
// 默认仅本地（console + 内存缓冲）；需要远端上报时在此配置 endpoint，
// 或由外部脚本注入 window.__monitorReport 接管。
setupErrorReport();
setupGlobalErrorReporting(app);

setupDirective(app);
setupI18n(app);
setupRouter(app);
setupStore(app);
setupFormCreate(app);

Object.entries(ElementPlusIcons).forEach(([name, comp]) => app.component(name, comp));

setupPermissionGuard();

// 建立 SSE 连接并开启字典实时同步
useSse().connect();
useDictStoreHook().setupDictSync();

app.mount("#app");
