import vue from "@vitejs/plugin-vue";
import AutoImport from "unplugin-auto-import/vite";
import { ElementPlusResolver } from "unplugin-vue-components/resolvers";
import { resolve } from "path";
import { defineConfig } from "vitest/config";

/**
 * Vitest 独立配置（P2-1 前端测试框架）
 *
 * 与 vite.config.ts 保持一致的点：`@` 别名指向 src、AutoImport 注入
 * （src 源码依赖 ref/defineStore/ElMessage 等自动导入）。
 * 不加载 UnoCSS / 组件自动注册 / mock dev server 等构建期插件，
 * 测试仅覆盖纯逻辑，不渲染组件。
 */
export default defineConfig({
  resolve: {
    alias: {
      "@": resolve(import.meta.dirname, "src"),
    },
  },
  plugins: [
    vue(),
    AutoImport({
      imports: ["vue", "pinia"],
      resolvers: [
        // importStyle: false —— 测试环境不引入组件样式
        ElementPlusResolver({ importStyle: false }),
      ],
      vueTemplate: true,
      dts: false,
      eslintrc: { enabled: false },
    }),
  ],
  test: {
    environment: "happy-dom",
    include: ["tests/**/*.spec.ts"],
  },
});
