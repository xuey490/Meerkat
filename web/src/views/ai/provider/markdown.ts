/**
 * 极小安全 Markdown 渲染器（AI 助手面板用）。
 *
 * 平台没有引入 markdown 库，这里覆盖助手回答里最常见的子集：
 * 围栏代码块、行内代码、粗体/斜体、链接、标题、有序/无序列表（支持嵌套与
 * 懒续行）、表格、引用块、分隔线。输入先整体 HTML 转义再解析，不引入任何
 * 原始 HTML，杜绝注入。
 */

/** STX 占位符：摘出代码片段时用，避免内部内容被其它规则改写。 */
const STX = "\u0000";

/** escapeHtml 转义 HTML 特殊字符。 */
function escapeHtml(text: string): string {
  return text
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

/** renderInline 行内元素：行内代码、粗体、斜体、链接。输入须已转义。 */
function renderInline(text: string): string {
  // 行内代码先摘出来，避免内部内容再被粗体/斜体/链接规则改写。
  const codes: string[] = [];
  let out = text.replace(/`([^`\n]+)`/g, (_match, code: string) => {
    codes.push(`<code class="md-inline">${code}</code>`);
    return `${STX}C${codes.length - 1}${STX}`;
  });
  out = out
    // 粗体（先于斜体，** 不会被误拆成两个单星）。
    .replace(/\*\*([^*\n]+)\*\*/g, "<strong>$1</strong>")
    // 斜体 *text*。
    .replace(/\*([^*\n]+)\*/g, "<em>$1</em>")
    // [文本](http...) 只放行 http(s) 链接。
    .replace(
      /\[([^\]]+)\]\((https?:\/\/[^)\s]+)\)/g,
      '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>'
    );
  return out.replace(
    new RegExp(`${STX}C(\\d+)${STX}`, "g"),
    (_match, index: string) => codes[Number(index)] ?? ""
  );
}

/** 块级中间结构：列表项由后续的分组阶段递归成树。 */
interface ItemBlock {
  kind: "item";
  indent: number;
  ordered: boolean;
  lines: string[];
}
interface HtmlBlock {
  kind: "html";
  value: string;
}
interface ParaBlock {
  kind: "para";
  lines: string[];
}
interface ListBlock {
  kind: "list";
  ordered: boolean;
  items: ListItem[];
}
type Block = ItemBlock | HtmlBlock | ParaBlock | ListBlock;

interface ListItem {
  lines: string[];
  children: Block[];
}

/** renderList 渲染一层列表（children 里可能还有更深的列表）。 */
function renderList(ordered: boolean, items: ListItem[]): string {
  const tag = ordered ? "ol" : "ul";
  let out = `<${tag} class="md-list">`;
  for (const item of items) {
    const children = item.children.map(renderBlock).join("");
    out += `<li>${item.lines.map(renderInline).join("<br/>")}${children}</li>`;
  }
  return `${out}</${tag}>`;
}

/** renderBlock 渲染单个块（列表块递归）。 */
function renderBlock(block: Block): string {
  if (block.kind === "html") return block.value;
  if (block.kind === "para") {
    return `<p class="md-p">${block.lines.map(renderInline).join("<br/>")}</p>`;
  }
  if (block.kind === "list") return renderList(block.ordered, block.items);
  return renderList(block.ordered, [{ lines: block.lines, children: [] }]);
}

/**
 * collectList 从 blocks[start] 起收集一层列表：indent 相同的是兄弟项，
 * 更深缩进的归入前一项 children（递归成嵌套列表），更浅缩进或非列表块结束。
 */
function collectList(
  blocks: Block[],
  start: number,
  indent: number
): { items: ListItem[]; next: number; ordered: boolean } {
  const first = blocks[start] as ItemBlock;
  const ordered = first.ordered;
  const items: ListItem[] = [];
  let index = start;
  while (index < blocks.length) {
    const block = blocks[index];
    if (block.kind !== "item" || block.indent < indent || block.ordered !== ordered) break;
    if (block.indent > indent) break;
    const item: ListItem = { lines: block.lines, children: [] };
    index++;
    // 更深缩进的连续列表项构成当前项的嵌套列表。
    while (index < blocks.length) {
      const child = blocks[index];
      if (child.kind !== "item" || child.indent <= indent) break;
      const nested = collectList(blocks, index, child.indent);
      item.children.push({ kind: "list", ordered: nested.ordered, items: nested.items });
      index = nested.next;
    }
    items.push(item);
  }
  return { items, next: index, ordered };
}

/** renderLines 把已转义的行渲染为 HTML 片段。 */
function renderLines(lines: string[]): string {
  // ---------------- 围栏代码块先整体摘出为占位行 ----------------
  const codeBlocks: string[] = [];
  const rest: string[] = [];
  let inFence = false;
  let fenceLang = "";
  let fenceBuf: string[] = [];
  for (const line of lines) {
    const opener = inFence ? null : line.match(/^```(\w*)\s*$/);
    if (opener) {
      inFence = true;
      fenceLang = opener[1];
      fenceBuf = [];
      continue;
    }
    if (inFence && /^```\s*$/.test(line)) {
      codeBlocks.push(
        `<pre class="md-code">${fenceLang ? `<span class="md-lang">${fenceLang}</span>` : ""}${fenceBuf.join("\n")}</pre>`
      );
      rest.push(`${STX}B${codeBlocks.length - 1}${STX}`);
      inFence = false;
      continue;
    }
    (inFence ? fenceBuf : rest).push(line);
  }
  // 流式输出时围栏可能还没闭合：剩余内容整体按代码处理。
  if (inFence) {
    codeBlocks.push(
      `<pre class="md-code">${fenceLang ? `<span class="md-lang">${fenceLang}</span>` : ""}${fenceBuf.join("\n")}</pre>`
    );
    rest.push(`${STX}B${codeBlocks.length - 1}${STX}`);
  }

  // ---------------- 逐行扫描成块 ----------------
  const blocks: Block[] = [];
  let para: string[] = [];
  let table: string[][] | null = null;
  let quote: string[] | null = null;
  let blankSeen = false;

  const flushPara = () => {
    if (para.length) {
      blocks.push({ kind: "para", lines: para });
      para = [];
    }
  };
  const flushTable = () => {
    if (!table) return;
    const [head, ...body] = table;
    blocks.push({
      kind: "html",
      value: `<table class="md-table"><thead><tr>${head
        .map((cell) => `<th>${renderInline(cell)}</th>`)
        .join("")}</tr></thead><tbody>${body
        .map((row) => `<tr>${row.map((cell) => `<td>${renderInline(cell)}</td>`).join("")}</tr>`)
        .join("")}</tbody></table>`,
    });
    table = null;
  };
  const flushQuote = () => {
    if (!quote) return;
    blocks.push({
      kind: "html",
      value: `<blockquote class="md-quote">${renderLines(quote)}</blockquote>`,
    });
    quote = null;
  };
  const splitRow = (line: string) =>
    line
      .trim()
      .replace(/^\|/, "")
      .replace(/\|$/, "")
      .split("|")
      .map((cell) => cell.trim());

  const listRe = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/;
  for (let index = 0; index < rest.length; index++) {
    const line = rest[index];
    const trimmed = line.trim();

    // 代码块占位行。
    if (new RegExp(`^${STX}B\\d+${STX}$`).test(trimmed)) {
      flushPara();
      flushTable();
      flushQuote();
      blocks.push({ kind: "html", value: trimmed });
      blankSeen = false;
      continue;
    }

    // 空行：结束段落/表格/引用，但不急于关闭列表（列表可跨空行延续）。
    if (!trimmed) {
      flushPara();
      flushTable();
      flushQuote();
      blankSeen = true;
      continue;
    }

    // 标题。
    const heading = line.match(/^(#{1,6})\s+(.*)$/);
    if (heading) {
      flushPara();
      flushTable();
      flushQuote();
      const level = heading[1].length;
      blocks.push({
        kind: "html",
        value: `<h${level} class="md-h">${renderInline(heading[2])}</h${level}>`,
      });
      blankSeen = false;
      continue;
    }

    // 分隔线。
    if (/^\s*(-{3,}|\*{3,}|_{3,})\s*$/.test(line)) {
      flushPara();
      flushTable();
      flushQuote();
      blocks.push({ kind: "html", value: '<hr class="md-hr"/>' });
      blankSeen = false;
      continue;
    }

    // 表格：当前行含 | 且下一行是 |---|---| 分隔行。
    const nextLine = index + 1 < rest.length ? rest[index + 1].trim() : "";
    if (
      line.includes("|") &&
      /^(\|?\s*:?-{3,}[\s:|-]*)\|(\s*:?-{3,}[\s:|-]*\|?)+$/.test(nextLine) &&
      nextLine.includes("|")
    ) {
      flushPara();
      flushQuote();
      table = [splitRow(line)];
      index++;
      blankSeen = false;
      continue;
    }
    if (table && line.includes("|")) {
      table.push(splitRow(line));
      blankSeen = false;
      continue;
    }

    // 引用块。文本已整体转义，原始的 > 在这里是 &gt;。
    if (/^\s*&gt;\s?/.test(line)) {
      flushPara();
      flushTable();
      if (!quote) quote = [];
      quote.push(line.replace(/^\s*&gt;\s?/, ""));
      blankSeen = false;
      continue;
    }

    // 列表项。
    const item = line.match(listRe);
    if (item) {
      flushPara();
      flushTable();
      flushQuote();
      blocks.push({
        kind: "item",
        indent: item[1].length,
        ordered: /\d/.test(item[2]),
        lines: [item[3]],
      });
      blankSeen = false;
      continue;
    }

    // 懒续行：列表项之后没有空行分隔的普通文本，并进当前列表项
    // （AI 输出常把长命令硬换行）；空行之后的文本另起段落。
    const last = blocks[blocks.length - 1];
    if (last && last.kind === "item" && !blankSeen) {
      last.lines.push(trimmed);
      continue;
    }
    flushTable();
    flushQuote();
    para.push(trimmed);
    blankSeen = false;
  }
  flushPara();
  flushTable();
  flushQuote();

  // ---------------- 渲染 ----------------
  const html: string[] = [];
  let index = 0;
  while (index < blocks.length) {
    const block = blocks[index];
    if (block.kind === "item") {
      const collected = collectList(blocks, index, block.indent);
      html.push(renderList(collected.ordered, collected.items));
      index = collected.next;
      continue;
    }
    html.push(renderBlock(block));
    index++;
  }
  const joined = html.join("");
  // 代码块占位还原。
  return joined.replace(
    new RegExp(`${STX}B(\\d+)${STX}`, "g"),
    (_match, i: string) => codeBlocks[Number(i)] ?? ""
  );
}

/** renderMarkdown 把助手回答渲染为安全的 HTML 片段。 */
export function renderMarkdown(input: string): string {
  if (!input) return "";
  return renderLines(escapeHtml(input).split("\n"));
}
