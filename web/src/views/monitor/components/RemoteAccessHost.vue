<template>
  <!--
    SSH 终端与远程桌面（RDP / VNC）的统一弹窗宿主。

    替代原先「点按钮 → router.push 新开标签页」的入口：改为最大化弹窗承载，
    不再占用标签栏，也不再受 keep-alive / out-in 过渡那套约束（多根节点导致白屏的坑）。

    两个查看器都是懒加载：远程桌面还要带 Guacamole 客户端，只有真正打开时才加载，
    避免拖慢服务器列表首屏。
  -->
  <el-dialog
    v-model="ssh.visible"
    fullscreen
    destroy-on-close
    :close-on-click-modal="false"
    class="remote-access-dialog"
  >
    <TerminalView
      v-if="ssh.visible"
      dialog-mode
      :agent-id-prop="ssh.agentId"
      :ticket-prop="ssh.ticket"
      @close="ssh.visible = false"
    />
  </el-dialog>

  <el-dialog
    v-model="rdp.visible"
    fullscreen
    destroy-on-close
    :close-on-click-modal="false"
    class="remote-access-dialog"
  >
    <RdpView
      v-if="rdp.visible"
      dialog-mode
      :agent-id-prop="rdp.agentId"
      :protocol-prop="rdp.protocol"
      @close="rdp.visible = false"
    />
  </el-dialog>
</template>

<script setup lang="ts">
import { defineAsyncComponent, reactive } from "vue";

const TerminalView = defineAsyncComponent(() => import("../terminal/index.vue"));
const RdpView = defineAsyncComponent(() => import("../rdp/index.vue"));

defineOptions({ name: "RemoteAccessHost" });

/** ssh SSH 终端弹窗状态。 */
const ssh = reactive({ visible: false, agentId: "", ticket: "" });

/** rdp 远程桌面弹窗状态。 */
const rdp = reactive({ visible: false, agentId: "", protocol: "" as "" | "rdp" | "vnc" });

/**
 * openSsh 打开 SSH 终端弹窗。
 *
 * 参数 Parameters:
 *   - agentId (string): 主机标识。
 *   - ticket (string): 一次性连接票据（调用方换取，30 秒内有效、取用即焚）。
 */
function openSsh(agentId: string, ticket: string): void {
  ssh.agentId = agentId;
  ssh.ticket = ticket;
  ssh.visible = true;
}

/**
 * openRemoteDesktop 打开远程桌面弹窗。
 *
 * 参数 Parameters:
 *   - agentId (string): 主机标识。
 *   - protocol ("rdp" | "vnc"): 协议，由入口按钮显式给出，
 *     避免服务端探测出与点击意图不符的协议（点 VNC 却进了 RDP）。
 */
function openRemoteDesktop(agentId: string, protocol: "rdp" | "vnc"): void {
  rdp.agentId = agentId;
  rdp.protocol = protocol;
  rdp.visible = true;
}

defineExpose({ openSsh, openRemoteDesktop });
</script>

<style scoped>
/*
  ⚠️ 下面四条必须写成 :global()，不能用 scoped 的 :deep()。

  el-dialog 会把内容 teleport 到 <body> 下，父组件的作用域属性（data-v-xxx）不会落到
  teleport 子树里的任何元素上，因此 `[data-v-xxx] .el-dialog__body` 这类后代选择器
  一个都不命中。这是实测出来的（不是推断）：
      · .el-dialog__body 的 padding 仍是全局覆盖里的 20px，而不是这里的 0；
      · 子元素实际高度 461px，比这里写的 min-height 还矮——把 min-height 改成 1020px
        后实测依旧 461px，足见整条规则从未生效。
  也就是说这里的 height / min-height 从来只是"看起来像生效了"。
  改成挂在 el-dialog 自定义类上的 :global() 才能真正命中
  （实测弹窗的 class 是 "el-dialog is-fullscreen remote-access-dialog"）。
*/

/*
  让 dialog 成为纵向 flex 容器，body 作为 flex 项撑满剩余高度。
  is-fullscreen 已保证 dialog 自身是满屏高（实测 900px = 视口高），
  因此 body 的高度由 flex 布局算出、是确定值，子元素的 height:100% 才能解析出真实高度。
*/
:global(.el-dialog.remote-access-dialog.is-fullscreen) {
  display: flex;
  flex-direction: column;
}

/*
  隐藏默认 header：两个查看器各自带工具栏（含返回/关闭按钮），
  再叠一层 dialog 标题栏既重复、又白占约 31px 高度。
*/
:global(.el-dialog.remote-access-dialog .el-dialog__header) {
  display: none;
}

:global(.el-dialog.remote-access-dialog .el-dialog__body) {
  flex: 1;
  min-height: 0;
  padding: 0;
  /*
    按内容高度决定是否出现右侧垂直滚动条：
      内容没超出 → 不显示、不占位；
      内容超出   → 出现滚动条，可以滚着看完。
    原先写死 overflow: hidden 会把超出部分直接裁掉，用户既看不到也滚不到。
    横向不滚：终端与远程桌面都是按宽度自适应的，出现横向滚动条只会让人困惑。
  */
  overflow-x: hidden;
  overflow-y: auto;
}

/*
  给两个查看器一个最小高度，防止窗口被压得很矮时（分屏、小屏、浏览器缩放）
  终端/画面被 flex 压成一条缝。

  注意：这条现在是兜底，不是主力——修好高度链之后子元素会按可用高度填满，
  所以这个值必须明显小于常见视口高度，否则会反过来把 body 撑出滚动条。
  （1020px 这类大于视口的取值会恒定溢出，正是「改大了也没变高」的由来。）
*/
:global(.el-dialog.remote-access-dialog .el-dialog__body > *) {
  min-height: 520px;
}
</style>

