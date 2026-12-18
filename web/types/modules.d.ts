/**
 * 第三方模块类型声明
 */

declare module "*.vue" {
  import type { DefineComponent } from "vue";
  const component: DefineComponent<{}, {}, any>;
  export default component;
}

declare module "sockjs-client/dist/sockjs.min.js" {
  import Client from "sockjs-client";
  export default Client;
}

/**
 * guacamole-common-js：Apache Guacamole 的浏览器端客户端。
 *
 * 为什么手写声明：该包不自带 .d.ts（npm 包里只有 dist/esm 与 dist/cjs 两个 JS 构建产物），
 * 因此类型只能自己声明。范围只覆盖本项目实际用到的 API——RDP 查看器
 * （views/monitor/rdp/index.vue）与会话录像回放（remote-session/components/RecordingPlayer.vue），
 * 不追求覆盖整份 API。
 *
 * 关于这个包本身：它只做了一件事——把 Apache Guacamole 官方 modules/*.js 拼接起来，
 * 再追加一行 `export default Guacamole;`（见其 package.json 的 build:esm 脚本），
 * 所以下面描述的仍是官方 guacamole-common-js 的浏览器 API。
 */
declare module "guacamole-common-js" {
  /** WebSocket 通道：把浏览器连接到服务端代理，由代理桥接到 guacd。 */
  export class WebSocketTunnel {
    constructor(url: string);
    /** 接收超时（毫秒）。 */
    receiveTimeout: number;
    onerror: (status: { message?: string }) => void;
  }

  /** 从静态 Guacamole 指令流读取数据的 HTTP 通道。 */
  export class StaticHTTPTunnel {
    constructor(url: string, crossDomain?: boolean, extraTunnelHeaders?: Record<string, string>);
    connect(data?: string): void;
    disconnect(): void;
  }

  /** 远程桌面画布与显示元素。 */
  export interface GuacamoleDisplay {
    /** 返回可挂载到 DOM 的容器元素。 */
    getElement(): HTMLElement;
    /** 返回绘制画布。 */
    getCanvas(): HTMLCanvasElement & { focus?: () => void };
    getWidth(): number;
    getHeight(): number;
    getScale(): number;
    scale(scale: number): void;
    onresize: ((width: number, height: number) => void) | null;
  }

  /** Guacamole 客户端：收发协议指令并渲染画面。 */
  export class Client {
    constructor(tunnel: unknown);
    /** 发起连接。parameters 为 `k=v&k=v` 形式；服务端会覆盖连接相关字段。 */
    connect(parameters: string): void;
    /** 断开连接。 */
    disconnect(): void;
    /** 取显示对象。 */
    getDisplay(): GuacamoleDisplay;
    /** 发送按键事件（pressed: 1 按下 / 0 抬起）。 */
    sendKeyEvent(pressed: number, keysym: number): void;
    /** 发送鼠标状态。 */
    sendMouseState(state: unknown, applyDisplayScale?: boolean): void;
    /** 上报画面尺寸，触发远端分辨率自适应。 */
    sendSize(width: number, height: number): void;
    /** 发送一条协议指令（如 "quality"，参数为字符串）。 */
    sendMessage(...args: (string | number)[]): void;
    /** 连接状态变化：3 已连接，5 已断开。 */
    onstatechange: (state: number) => void;
    /** 出错回调。 */
    onerror: (status: { message?: string }) => void;
    /** 服务端剪贴板内容。 */
    onclipboard: (stream: { onblob: (cb: (blob: Blob) => void) => void }) => void;
  }

  /** 键盘输入桥接。 */
  export class Keyboard {
    constructor(element: Document | HTMLElement);
    onkeydown: ((keysym: number) => boolean | void) | null;
    onkeyup: ((keysym: number) => void) | null;
    reset(): void;
  }

  /** 鼠标输入桥接。 */
  export class Mouse {
    constructor(element: HTMLElement);
    onmousedown: (state: unknown) => void;
    onmouseup: (state: unknown) => void;
    onmousemove: (state: unknown) => void;
  }

  /** 会话录像回放：加载 .guac 指令流并在画布上重放。 */
  export class SessionRecording {
    constructor(source: Blob | StaticHTTPTunnel);
    /** 开始加载录像。 */
    connect(): void;
    /** 停止加载并释放底层通道。 */
    abort(): void;
    /** 播放。 */
    play(): void;
    /** 暂停。 */
    pause(): void;
    /** 跳转到指定位置（毫秒）。 */
    seek(position: number): void;
    /** 录像总时长（毫秒）。 */
    getDuration(): number;
    /** 当前播放位置（毫秒）。 */
    getPosition(): number;
    /** 取显示对象。 */
    getDisplay(): GuacamoleDisplay;
    /** 加载完成（此时 getDuration 有效）。 */
    onload: () => void;
    /** 播放中，参数为当前位置（毫秒）。 */
    onprogress: (position: number) => void;
    onplay: () => void;
    onpause: () => void;
    onerror: (error: { message?: string }) => void;
  }

  const Guacamole: {
    WebSocketTunnel: typeof WebSocketTunnel;
    Client: typeof Client;
    Keyboard: typeof Keyboard;
    Mouse: typeof Mouse;
    StaticHTTPTunnel: typeof StaticHTTPTunnel;
    SessionRecording: typeof SessionRecording;
  };

  export default Guacamole;
}
