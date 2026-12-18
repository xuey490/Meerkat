<template>
  <div v-loading="initialLoading" class="dash">
    <!-- 顶部概览 -->
    <section class="hero">
      <div class="hero__orb hero__orb--a" />
      <div class="hero__orb hero__orb--b" />
      <div class="hero__main">
        <div class="hero__identity">
          <div class="hero__avatar">
            <img v-if="userStore.userInfo.avatar" :src="userStore.userInfo.avatar" alt="" />
            <el-icon v-else :size="24"><User /></el-icon>
          </div>
          <div class="hero__text">
            <div class="hero__title-row">
              <h1 class="hero__greeting">{{ greetings }}</h1>
              <span class="hero__date">{{ currentDateStr }}</span>
            </div>
            <p class="hero__summary">
              <template v-if="monitorOverview.total > 0">
                当前
                <strong class="is-primary">{{ monitorOverview.online }}</strong>
                / {{ monitorOverview.total }} 台主机在线，
                <strong :class="monitorOverview.activeAlerts > 0 ? 'is-danger' : 'is-success'">
                  {{ monitorOverview.activeAlerts }}
                </strong>
                条活跃告警，
                <strong class="is-violet">{{ eventStats.incidentsOpen }}</strong>
                个事件待处置，安全评分
                <strong :class="`is-${scoreTone}`">{{ securityOverview.total }}</strong>
                分。
              </template>
              <template v-else>
                尚未接入被监控主机，先前往服务器列表完成 Agent 接入与指标采集。
              </template>
            </p>
          </div>
        </div>
        <div class="hero__actions">
          <span class="live-pill" :class="{ 'is-on': isConnected }">
            <span class="live-pill__dot" />
            {{ isConnected ? "实时同步中" : "实时通道重连中" }}
          </span>
          <span class="hero__updated">更新于 {{ lastUpdatedText }}</span>
          <button
            class="icon-btn"
            type="button"
            title="刷新全部数据"
            :disabled="refreshing"
            @click="refreshAll"
          >
            <el-icon :size="15" :class="{ 'is-spinning': refreshing }"><Refresh /></el-icon>
          </button>
        </div>
      </div>
      <div class="hero__footer">
        <nav class="hero__nav" aria-label="快捷入口">
          <button
            v-for="link in quickLinks"
            :key="link.path"
            class="quick-chip"
            type="button"
            @click="go(link.path)"
          >
            <el-icon :size="14"><component :is="link.icon" /></el-icon>
            <span>{{ link.label }}</span>
          </button>
        </nav>
        <div class="hero__social">
          <a
            class="social-link"
            href="https://github.com/xuey490/Meerkat"
            target="_blank"
            rel="noopener"
            title="GitHub"
          >
            <span class="i-svg:github" />
          </a>
          <a
            class="social-link"
            href="https://gitee.com/fsscms/Meerkat"
            target="_blank"
            rel="noopener"
            title="Gitee"
          >
            <span class="i-svg:gitee" />
          </a>
        </div>
      </div>
    </section>

    <!-- 核心指标 -->
    <section class="kpi-grid">
      <article class="kpi" style="--accent: var(--el-color-primary)" @click="go('/monitor/agents')">
        <div class="kpi__top">
          <span class="kpi__icon">
            <el-icon :size="17"><Monitor /></el-icon>
          </span>
          <span class="kpi__label">主机在线</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ monitorOverview.online }}</strong>
          <span class="kpi__unit">/ {{ monitorOverview.total }} 台</span>
          <span class="kpi__tag">{{ onlineRate }}%</span>
        </div>
        <div class="kpi__bar" aria-hidden="true">
          <span class="kpi__bar-seg is-online" :style="{ width: `${hostPercent.online}%` }" />
          <span class="kpi__bar-seg is-suspect" :style="{ width: `${hostPercent.suspect}%` }" />
          <span class="kpi__bar-seg is-offline" :style="{ width: `${hostPercent.offline}%` }" />
        </div>
        <div class="kpi__meta">
          <span>
            <i class="dot dot--success" />
            在线 {{ monitorOverview.online }}
          </span>
          <span>
            <i class="dot dot--warning" />
            疑似 {{ monitorOverview.suspect }}
          </span>
          <span>
            <i class="dot dot--muted" />
            离线 {{ monitorOverview.offline }}
          </span>
        </div>
        <div class="kpi__foot">
          Telegraf 异常 {{ telegrafIssue }} · 队列积压 {{ queueIssue }} 台
        </div>
      </article>

      <article class="kpi" style="--accent: var(--el-color-danger)" @click="go('/monitor/alerts')">
        <div class="kpi__top">
          <span class="kpi__icon">
            <el-icon :size="17"><Bell /></el-icon>
          </span>
          <span class="kpi__label">活跃告警</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ alertsTotal }}</strong>
          <span class="kpi__unit">条</span>
          <span class="kpi__tag">待确认 {{ alertStats.unacked }}</span>
        </div>
        <div class="kpi__meta">
          <span>
            <i class="dot dot--danger" />
            严重 {{ alertStats.critical }}
          </span>
          <span>
            <i class="dot dot--warning" />
            警告 {{ alertStats.warning }}
          </span>
        </div>
        <div class="kpi__foot">已确认 {{ alertStats.acked }} 条 · 点击查看详情</div>
      </article>

      <article
        class="kpi"
        style="--accent: var(--el-color-warning)"
        @click="go('/security/overview')"
      >
        <div class="kpi__top">
          <span class="kpi__icon">
            <el-icon :size="17"><Lock /></el-icon>
          </span>
          <span class="kpi__label">安全评分</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ securityOverview.total }}</strong>
          <span class="kpi__unit">/ 100</span>
          <span class="kpi__tag" :class="`is-${scoreTone}`">
            {{ securityOverview.grade || "未评分" }}
          </span>
        </div>
        <div class="kpi__meta">
          <span>基线 {{ securityOverview.baseline }}/40</span>
          <span>登录 {{ securityOverview.login }}/20</span>
          <span>防火墙 {{ securityOverview.firewall }}/15</span>
        </div>
        <div class="kpi__foot">
          体检覆盖 {{ securityAgents.scanned }}/{{ securityAgents.total }} 台 · 更新于
          {{ formatClock(securityOverview.scoredAt) }}
        </div>
      </article>

      <article
        class="kpi"
        style="--accent: var(--dash-violet)"
        @click="go('/monitor/event-center')"
      >
        <div class="kpi__top">
          <span class="kpi__icon">
            <el-icon :size="17"><Tickets /></el-icon>
          </span>
          <span class="kpi__label">待处置事件</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ eventStats.incidentsOpen }}</strong>
          <span class="kpi__unit">个</span>
          <span class="kpi__tag">24h +{{ eventStats.incidents24h }}</span>
        </div>
        <div class="kpi__meta">
          <span>24h 信号 {{ eventStats.signals24h }}</span>
          <span>处置动作 {{ eventStats.actions24h }}</span>
        </div>
        <div class="kpi__foot">
          策略{{ eventRunState }} · 已接管 {{ eventStats.byStatus?.taken_over ?? 0 }}
        </div>
      </article>

      <article class="kpi" style="--accent: var(--dash-teal)" @click="go('/monitor/change')">
        <div class="kpi__top">
          <span class="kpi__icon">
            <el-icon :size="17"><Operation /></el-icon>
          </span>
          <span class="kpi__label">变更事件</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ changeTotal }}</strong>
          <span class="kpi__unit">条</span>
          <span class="kpi__tag" :class="{ 'is-danger': changeSuspicious > 0 }">
            可疑 {{ changeSuspicious }}
          </span>
        </div>
        <div class="kpi__meta">
          <span>正常 {{ verdictValue("normal") }}</span>
          <span>待观察 {{ verdictValue("unclear") }}</span>
        </div>
        <div class="kpi__foot">
          哈希链{{ changeChain?.ok ? "完整" : "待校验" }} · 最近 {{ relativeTime(changeLastAt) }}
        </div>
      </article>

      <article class="kpi" style="--accent: var(--el-color-success)" @click="go('/system/online')">
        <div class="kpi__top">
          <span class="kpi__icon">
            <el-icon :size="17"><View /></el-icon>
          </span>
          <span class="kpi__label">今日访问</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ visitOverview.todayPvCount }}</strong>
          <span class="kpi__unit">PV</span>
          <span class="kpi__tag" :class="`is-${pvGrowth.tone}`">
            <el-icon v-if="pvGrowth.dir === 'up'" :size="11"><ArrowUp /></el-icon>
            <el-icon v-else-if="pvGrowth.dir === 'down'" :size="11"><ArrowDown /></el-icon>
            {{ pvGrowth.text }}
          </span>
        </div>
        <div class="kpi__meta">
          <span>访客 UV {{ visitOverview.todayUvCount }}</span>
          <span>累计 PV {{ totalPvText }}</span>
        </div>
        <div class="kpi__foot">
          在线用户 {{ onlineOverview.userTotal }} 人 · 会话 {{ onlineOverview.total }} 个
        </div>
      </article>
    </section>

    <!-- 访问趋势 + 安全态势 -->
    <section class="grid-charts">
      <article class="panel panel--trend">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16"><TrendCharts /></el-icon>
            </span>
            <div>
              <h3 class="panel__title">访问趋势</h3>
              <p class="panel__sub">页面浏览量与独立访客变化</p>
            </div>
          </div>
          <div class="panel__tools">
            <div class="chart-legend">
              <span class="chart-legend__item">
                <i class="legend-dot legend-dot--pv" />
                今日浏览量 {{ visitOverview.todayPvCount }}
              </span>
              <span class="chart-legend__item">
                <i class="legend-dot legend-dot--uv" />
                今日访客 {{ visitOverview.todayUvCount }}
              </span>
            </div>
            <div class="seg-toggle">
              <button
                type="button"
                :class="{ 'is-active': trendRange === 7 }"
                @click="trendRange = 7"
              >
                近 7 天
              </button>
              <button
                type="button"
                :class="{ 'is-active': trendRange === 30 }"
                @click="trendRange = 30"
              >
                近 30 天
              </button>
            </div>
          </div>
        </header>
        <div class="trend-stats">
          <div class="trend-stat">
            <span>今日浏览量</span>
            <strong>{{ visitOverview.todayPvCount }}</strong>
          </div>
          <div class="trend-stat">
            <span>今日访客</span>
            <strong>{{ visitOverview.todayUvCount }}</strong>
          </div>
          <div class="trend-stat">
            <span>较昨日</span>
            <strong :class="`is-${pvGrowth.tone}`">
              <el-icon v-if="pvGrowth.dir === 'up'" :size="13"><ArrowUp /></el-icon>
              <el-icon v-else-if="pvGrowth.dir === 'down'" :size="13"><ArrowDown /></el-icon>
              {{ pvGrowth.text }}
            </strong>
          </div>
          <div class="trend-stat">
            <span>累计浏览量</span>
            <strong>{{ totalPvText }}</strong>
          </div>
          <div class="trend-stat">
            <span>累计访客</span>
            <strong>{{ totalUvText }}</strong>
          </div>
        </div>
        <div class="panel__body panel__body--chart">
          <ECharts :options="visitTrendChartOptions" height="268px" />
        </div>
      </article>

      <article class="panel panel--security">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16"><Lock /></el-icon>
            </span>
            <div>
              <h3 class="panel__title">安全态势</h3>
              <p class="panel__sub">主机安全五维评分与模块得分</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/security/overview')">
            安全中心
            <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="security-body">
          <div class="security-score">
            <div class="score-ring" :style="{ '--ring-color': scoreColorVar }">
              <svg viewBox="0 0 120 120" aria-hidden="true">
                <circle class="score-ring__track" cx="60" cy="60" r="52" />
                <circle
                  class="score-ring__bar"
                  cx="60"
                  cy="60"
                  r="52"
                  :stroke-dasharray="RING_CIRCUMFERENCE"
                  :stroke-dashoffset="ringOffset"
                />
              </svg>
              <div class="score-ring__center">
                <strong>{{ securityOverview.total }}</strong>
                <span>综合评分</span>
              </div>
            </div>
            <div class="security-score__meta">
              <span class="grade-pill" :class="`is-${scoreTone}`">
                {{ securityOverview.grade || "未评分" }}
              </span>
              <p>满分 100 · 基线 40 / 登录 20 / 防火墙 15 / FIM 15 / 威胁 10</p>
              <p class="security-score__time">
                更新于 {{ relativeTime(securityOverview.scoredAt) }}
              </p>
            </div>
          </div>
          <div class="security-modules">
            <div
              v-for="m in securityModules"
              :key="m.key"
              class="module-row"
              :title="m.summary || m.label"
            >
              <div class="module-row__meta">
                <span class="module-row__label">{{ m.label }}</span>
                <span class="module-row__score">
                  <b>{{ m.score }}</b>
                  / {{ m.max }}
                </span>
              </div>
              <div class="module-row__track">
                <span
                  class="module-row__bar"
                  :class="`is-${m.tone}`"
                  :style="{ width: `${m.percent}%` }"
                />
              </div>
            </div>
          </div>
          <div class="security-foot">
            <span>
              <el-icon :size="13"><Aim /></el-icon>
              体检覆盖 {{ securityAgents.scanned }} / {{ securityAgents.total }} 台
            </span>
            <span>平均基线得分 {{ securityAgents.avgScore }}</span>
          </div>
        </div>
      </article>
    </section>

    <!-- 主机资源 + 活跃告警 -->
    <section class="grid-ops">
      <article class="panel panel--hosts">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16"><Monitor /></el-icon>
            </span>
            <div>
              <h3 class="panel__title">主机资源态势</h3>
              <p class="panel__sub">内存 · 负载 · 进程 · 端口 · 上报队列</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/agents')">
            全部主机
            <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="host-list">
          <div
            v-for="h in hostRows"
            :key="h.id"
            class="host-row"
            :class="{ 'is-offline': h.offline }"
            @click="go(`/monitor/agents/${encodeURIComponent(h.id)}`)"
          >
            <div class="host-row__main">
              <div class="host-row__title">
                <span class="status-dot" :class="`is-${h.statusTone}`" />
                <strong class="host-row__name">{{ h.hostname }}</strong>
                <span class="mini-pill">{{ h.osLabel }}</span>
                <span class="mini-pill mini-pill--soft">{{ h.envLabel }}</span>
                <span v-if="h.offline" class="mini-pill mini-pill--danger">离线</span>
              </div>
              <div class="host-row__sub">
                <span>{{ h.ip }}</span>
                <span class="sep">·</span>
                <span>{{ h.osVersion }}</span>
                <span class="sep">·</span>
                <span>{{ h.cores }} 核</span>
                <span class="sep">·</span>
                <span>{{ h.offline ? `最后心跳 ${h.heartbeatText}` : h.uptimeLabel }}</span>
              </div>
              <div class="host-row__mem">
                <div class="host-row__mem-head">
                  <span>内存 {{ h.memPercentText }}%</span>
                  <span>{{ h.memUsedText }} / {{ h.memTotalText }}</span>
                </div>
                <div class="meter">
                  <span
                    class="meter__bar"
                    :class="`is-${h.memTone}`"
                    :style="{ width: `${h.memPercent}%` }"
                  />
                </div>
              </div>
            </div>
            <div class="host-row__stats">
              <div class="host-stat">
                <span>1m 负载</span>
                <strong>{{ h.loadText }}</strong>
              </div>
              <div class="host-stat">
                <span>进程</span>
                <strong>{{ h.processCount }}</strong>
              </div>
              <div class="host-stat">
                <span>监听端口</span>
                <strong>{{ h.listeningPortCount }}</strong>
              </div>
              <div class="host-stat">
                <span>上报队列</span>
                <strong :class="{ 'is-warning': h.queuePercent > 0 }">{{ h.queueText }}</strong>
              </div>
            </div>
          </div>
          <el-empty v-if="!hostRows.length" description="暂无纳管主机" :image-size="60" />
        </div>
      </article>

      <article class="panel panel--alerts">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16"><Bell /></el-icon>
            </span>
            <div>
              <h3 class="panel__title">活跃告警</h3>
              <p class="panel__sub">按级别与触发时间排序</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/alerts')">
            告警中心
            <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="alert-list">
          <div v-for="a in topAlerts" :key="a.id" class="alert-row" @click="go('/monitor/alerts')">
            <span class="alert-row__icon" :class="`is-${alertLevelTone(a)}`">
              <el-icon :size="15"><WarningFilled /></el-icon>
            </span>
            <div class="alert-row__body">
              <div class="alert-row__title">{{ alertTitle(a) }}</div>
              <div class="alert-row__sub">
                <span>{{ agentName(a.agentId) }}</span>
                <span class="sep">·</span>
                <span>{{ relativeTime(a.firstFiredAt) }}触发</span>
                <template v-if="a.repeatCount">
                  <span class="sep">·</span>
                  <span>重申 {{ a.repeatCount }} 次</span>
                </template>
              </div>
            </div>
            <div class="alert-row__side">
              <span class="level-pill" :class="`is-${alertLevelTone(a)}`">
                {{ alertLevelLabel(a) }}
              </span>
              <span class="ack-text" :class="{ 'is-acked': a.acknowledged }">
                {{ a.acknowledged ? "已确认" : "待确认" }}
              </span>
            </div>
          </div>
          <el-empty v-if="!topAlerts.length" description="当前没有活跃告警" :image-size="60" />
        </div>
        <div class="panel__foot">
          <span>共 {{ alertsTotal }} 条活跃告警</span>
          <span>
            严重 {{ alertStats.critical }} · 警告 {{ alertStats.warning }} · 待确认
            {{ alertStats.unacked }}
          </span>
        </div>
      </article>
    </section>

    <!-- 事件中心 + 变更管理 + 计划任务/系统动态 -->
    <section class="grid-bottom">
      <article class="panel panel--events">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16"><Tickets /></el-icon>
            </span>
            <div>
              <h3 class="panel__title">事件中心</h3>
              <p class="panel__sub">信号聚合 · 事件处置 · 策略响应</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/event-center')">
            事件中心
            <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="mini-stats">
          <div class="mini-stat">
            <span>24h 信号</span>
            <strong>{{ eventStats.signals24h }}</strong>
          </div>
          <div class="mini-stat">
            <span>24h 事件</span>
            <strong>{{ eventStats.incidents24h }}</strong>
          </div>
          <div class="mini-stat">
            <span>处置动作</span>
            <strong>{{ eventStats.actions24h }}</strong>
          </div>
        </div>
        <div class="sub-block">
          <div class="sub-block__head">
            <span>事件分类</span>
            <span>待处置 / 总数</span>
          </div>
          <div v-for="f in eventFamilyBars" :key="f.key" class="bar-row">
            <span class="bar-row__label" :title="f.label">{{ f.label }}</span>
            <div class="bar-row__track">
              <span class="bar-row__bar is-violet" :style="{ width: `${f.percent}%` }" />
            </div>
            <span class="bar-row__value">
              <b>{{ f.open }}</b>
              / {{ f.total }}
            </span>
          </div>
          <div v-if="!eventFamilyBars.length" class="empty-tip">暂无事件数据</div>
        </div>
        <div class="sub-block">
          <div class="sub-block__head">
            <span>待处置事件</span>
            <span class="run-state">
              <i class="dot" :class="`dot--${eventRunTone}`" />
              {{ eventRunState }}
            </span>
          </div>
          <div
            v-for="inc in openIncidents"
            :key="inc.id"
            class="incident-row"
            @click="go('/monitor/event-center')"
          >
            <span class="level-pill" :class="`is-${incidentTone(inc.severity)}`">
              {{ incidentLabel(inc.severity) }}
            </span>
            <div class="incident-row__body">
              <div class="incident-row__title">{{ inc.title }}</div>
              <div class="incident-row__sub">
                {{ inc.agentName || inc.agentId }} · 触发 {{ inc.count }} 次
              </div>
            </div>
          </div>
          <div v-if="!openIncidents.length" class="empty-tip">当前没有待处置事件</div>
        </div>
        <div class="panel__foot">
          <span>
            待处置 {{ eventStats.incidentsOpen }} · 已接管
            {{ eventStats.byStatus?.taken_over ?? 0 }}
          </span>
          <span>
            已忽略 {{ eventStats.byStatus?.ignored ?? 0 }} · 累计 {{ eventStats.incidentsTotal }}
          </span>
        </div>
      </article>

      <article class="panel panel--changes">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16"><Operation /></el-icon>
            </span>
            <div>
              <h3 class="panel__title">变更管理</h3>
              <p class="panel__sub">配置 · 软件包 · 服务 · 账号 · 防火墙 · 定时任务</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/change')">
            变更管理
            <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="change-top">
          <div class="change-total">
            <span>累计变更</span>
            <strong>{{ changeTotal }}</strong>
          </div>
          <span v-if="changeSuspicious > 0" class="level-pill is-danger">
            可疑 {{ changeSuspicious }}
          </span>
          <span class="chain-pill" :class="{ 'is-ok': changeChain?.ok }">
            <el-icon :size="12"><CircleCheckFilled /></el-icon>
            哈希链{{ changeChain?.ok ? "完整" : "待校验" }} · {{ changeChain?.checked ?? 0 }} 条
          </span>
        </div>
        <div class="verdict-bar">
          <span
            v-for="v in verdictSegments"
            :key="v.key"
            class="verdict-bar__seg"
            :class="`is-${v.key}`"
            :style="{ width: `${v.percent}%` }"
            :title="`${v.label} ${v.value}`"
          />
        </div>
        <div class="verdict-legend">
          <span v-for="v in verdictSegments" :key="v.key">
            <i class="dot" :class="`dot--${v.key}`" />
            {{ v.label }}
            <b>{{ v.value }}</b>
          </span>
        </div>
        <div class="sub-block">
          <div class="sub-block__head">
            <span>变更类型分布</span>
            <span>共 {{ changeTotal }} 条</span>
          </div>
          <div class="kind-grid">
            <div v-for="k in changeKinds" :key="k.key" class="kind-item">
              <div class="kind-item__meta">
                <span>{{ k.label }}</span>
                <b>{{ k.value }}</b>
              </div>
              <div class="bar-row__track">
                <span class="bar-row__bar is-teal" :style="{ width: `${k.percent}%` }" />
              </div>
            </div>
          </div>
          <div v-if="!changeKinds.length" class="empty-tip">暂无变更数据</div>
        </div>
        <div class="panel__foot">
          <span>近 24h 可疑 {{ changeSuspicious24h }} 条</span>
          <span>最近变更 {{ relativeTime(changeLastAt) }}</span>
        </div>
      </article>

      <article class="panel panel--jobs">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon">
              <el-icon :size="16">
                <Timer v-if="activeTab === 'jobs'" />
                <Document v-else />
              </el-icon>
            </span>
            <div>
              <h3 class="panel__title">{{ activeTab === "jobs" ? "计划任务" : "系统动态" }}</h3>
              <p class="panel__sub">
                {{ activeTab === "jobs" ? "定时巡检与自动备份执行情况" : "最近的后台管理操作记录" }}
              </p>
            </div>
          </div>
          <div class="seg-toggle seg-toggle--sm">
            <button
              type="button"
              :class="{ 'is-active': activeTab === 'jobs' }"
              @click="activeTab = 'jobs'"
            >
              计划任务
            </button>
            <button
              type="button"
              :class="{ 'is-active': activeTab === 'activity' }"
              @click="activeTab = 'activity'"
            >
              系统动态
            </button>
          </div>
        </header>

        <template v-if="activeTab === 'jobs'">
          <div class="job-list">
            <div v-for="j in jobRows" :key="j.id" class="job-row" @click="go('/monitor/job')">
              <span class="status-dot" :class="j.enabled ? 'is-success' : 'is-muted'" />
              <div class="job-row__body">
                <div class="job-row__title">
                  <span class="job-row__name">{{ j.name }}</span>
                  <span class="mini-pill mini-pill--soft">{{ j.targetLabel }}</span>
                </div>
                <div class="job-row__sub">
                  <el-icon :size="12"><Timer /></el-icon>
                  <span>{{ j.cron }}</span>
                </div>
              </div>
              <div class="job-row__side">
                <span class="job-status" :class="`is-${j.lastStatusTone}`">
                  {{ j.lastStatusLabel }}
                </span>
                <span class="job-row__time">{{ j.lastRunText }}</span>
              </div>
            </div>
            <el-empty v-if="!jobRows.length" description="暂无计划任务" :image-size="56" />
          </div>
          <div class="panel__foot">
            <span>已启用 {{ enabledJobCount }} / {{ jobRows.length }} 项</span>
            <button class="foot-link" type="button" @click="go('/monitor/job')">
              任务日志
              <el-icon :size="11"><ArrowRight /></el-icon>
            </button>
          </div>
        </template>

        <template v-else>
          <div class="log-list">
            <div v-for="l in operLogRows" :key="l.id" class="log-row">
              <span class="log-row__module">{{ l.moduleLabel }}</span>
              <div class="log-row__body">
                <div class="log-row__title" :title="l.title">{{ l.title }}</div>
                <div class="log-row__sub">{{ l.operator }} · {{ l.timeText }}</div>
              </div>
              <span class="status-dot" :class="l.ok ? 'is-success' : 'is-danger'" />
            </div>
            <el-empty v-if="!operLogRows.length" description="暂无操作记录" :image-size="56" />
          </div>
          <div class="panel__foot">
            <span>最近 {{ operLogRows.length }} 条操作</span>
            <button class="foot-link" type="button" @click="go('/system/log')">
              操作日志
              <el-icon :size="11"><ArrowRight /></el-icon>
            </button>
          </div>
        </template>
      </article>
    </section>
  </div>
</template>

<script setup lang="ts">
defineOptions({ name: "Dashboard", inheritAttrs: false });

import { computed, onMounted, ref, watch } from "vue";
import { useRouter } from "vue-router";
import { useUserStore } from "@/stores/user";
import { useSettingsStore } from "@/stores/settings";
import {
  Aim,
  ArrowDown,
  ArrowRight,
  ArrowUp,
  Bell,
  CircleCheckFilled,
  Connection,
  Cpu,
  Document,
  Lock,
  Monitor,
  Operation,
  Refresh,
  Tickets,
  Timer,
  TrendCharts,
  User,
  View,
  WarningFilled,
} from "@element-plus/icons-vue";
import { useDashboard, formatClock, relativeTime } from "./composables/useDashboard";
import type { VisitTrendDetail } from "@/api/system/log";

const router = useRouter();
const userStore = useUserStore();
const settingsStore = useSettingsStore();

const {
  isConnected,
  initialLoading,
  refreshing,
  lastUpdatedText,
  trendRange,
  monitorOverview,
  securityOverview,
  securityAgents,
  eventStats,
  openIncidents,
  changeChain,
  visitOverview,
  visitTrend,
  onlineOverview,
  hostPercent,
  onlineRate,
  telegrafIssue,
  queueIssue,
  hostRows,
  agentName,
  alertStats,
  alertsTotal,
  topAlerts,
  alertLevelLabel,
  alertLevelTone,
  alertTitle,
  securityModules,
  scoreTone,
  scoreColorVar,
  ringOffset,
  RING_CIRCUMFERENCE,
  eventFamilyBars,
  eventRunState,
  eventRunTone,
  incidentLabel,
  incidentTone,
  changeTotal,
  changeSuspicious,
  changeSuspicious24h,
  changeLastAt,
  verdictSegments,
  verdictValue,
  changeKinds,
  pvGrowth,
  totalPvText,
  totalUvText,
  jobRows,
  enabledJobCount,
  operLogRows,
  refreshAll,
  loadOperLogs,
} = useDashboard();

const activeTab = ref<"jobs" | "activity">("jobs");

watch(activeTab, (tab) => {
  if (tab === "activity") loadOperLogs();
});

const quickLinks = [
  { label: "监控总览", path: "/monitor/overview", icon: Monitor },
  { label: "服务器列表", path: "/monitor/agents", icon: Cpu },
  { label: "告警中心", path: "/monitor/alerts", icon: Bell },
  { label: "事件中心", path: "/monitor/event-center", icon: Tickets },
  { label: "变更管理", path: "/monitor/change", icon: Operation },
  { label: "安全态势", path: "/security/overview", icon: Lock },
  { label: "计划任务", path: "/monitor/job", icon: Timer },
  { label: "在线用户", path: "/system/online", icon: Connection },
];

const greetings = computed(() => {
  const name = userStore.userInfo.nickname || userStore.userInfo.username || "管理员";
  const hour = new Date().getHours();
  if (hour >= 6 && hour < 8) return `早安，${name}`;
  if (hour >= 8 && hour < 12) return `上午好，${name}`;
  if (hour >= 12 && hour < 18) return `下午好，${name}`;
  if (hour >= 18 && hour < 24) return `晚上好，${name}`;
  return `夜深了，${name}`;
});

const currentDateStr = computed(() => {
  const d = new Date();
  const week = ["日", "一", "二", "三", "四", "五", "六"];
  return `${d.getFullYear()}年${d.getMonth() + 1}月${d.getDate()}日 星期${week[d.getDay()]}`;
});

function go(path: string) {
  router.push(path);
}

// ---------- 访问趋势图 ----------
const visitTrendChartOptions = ref({});

function getCssVar(name: string, fallback: string) {
  if (typeof window === "undefined") return fallback;
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim() || fallback;
}

function colorWithAlpha(color: string, alpha: number) {
  const value = color.trim();
  if (value.startsWith("#")) {
    const hex =
      value.length === 4
        ? `#${value[1]}${value[1]}${value[2]}${value[2]}${value[3]}${value[3]}`
        : value;
    const rgb = Number.parseInt(hex.slice(1), 16);
    const r = (rgb >> 16) & 255;
    const g = (rgb >> 8) & 255;
    const b = rgb & 255;
    return `rgba(${r}, ${g}, ${b}, ${alpha})`;
  }
  const parts = value.match(/\d+(\.\d+)?/g);
  if (parts && parts.length >= 3) {
    return `rgba(${parts[0]}, ${parts[1]}, ${parts[2]}, ${alpha})`;
  }
  return value;
}

interface TooltipItem {
  axisValue?: string;
  seriesName?: string;
  value?: string | number;
  color?: string;
}

function updateVisitTrendChartOptions(d: VisitTrendDetail) {
  const primary = getCssVar("--el-color-primary", "#409eff");
  const success = getCssVar("--el-color-success", "#67c23a");
  const textSecondary = getCssVar("--el-text-color-secondary", "#909399");
  const textPrimary = getCssVar("--el-text-color-primary", "#303133");
  const borderLighter = getCssVar("--el-border-color-lighter", "#ebeef5");
  const bgOverlay = getCssVar("--el-bg-color-overlay", "#ffffff");

  const dates = (d.dates || []).map((v) => (v.length >= 10 ? v.slice(5) : v));
  const pvList = d.pvList || [];
  const uvList = d.uvList || [];
  const isLong = dates.length > 10;

  visitTrendChartOptions.value = {
    animationDuration: 700,
    animationEasing: "cubicOut",
    tooltip: {
      trigger: "axis",
      backgroundColor: bgOverlay,
      borderColor: colorWithAlpha(borderLighter, 0.9),
      borderWidth: 1,
      padding: [10, 14],
      textStyle: { color: textPrimary, fontSize: 12 },
      extraCssText: "box-shadow: 0 12px 30px rgb(15 23 42 / 14%); border-radius: 10px;",
      axisPointer: {
        type: "line",
        lineStyle: { color: colorWithAlpha(primary, 0.35), type: "dashed" },
      },
      formatter: (params: TooltipItem[]) => {
        if (!Array.isArray(params) || !params.length) return "";
        const title = params[0]?.axisValue ?? "";
        const rows = params
          .map(
            (p) =>
              `<div style="display:flex;align-items:center;gap:8px;margin-top:6px;min-width:128px;">` +
              `<span style="display:inline-block;width:8px;height:8px;border-radius:50%;background:${p.color};"></span>` +
              `<span style="color:${textSecondary};">${p.seriesName}</span>` +
              `<b style="margin-left:auto;color:${textPrimary};font-weight:600;">${p.value ?? 0}</b>` +
              `</div>`
          )
          .join("");
        return `<div style="font-weight:600;margin-bottom:2px;">${title}</div>${rows}`;
      },
    },
    grid: { left: 8, right: 16, top: 20, bottom: 8 },
    xAxis: {
      type: "category",
      boundaryGap: false,
      data: dates,
      axisTick: { show: false },
      axisLine: { lineStyle: { color: colorWithAlpha(borderLighter, 0.9) } },
      axisLabel: {
        fontSize: 11,
        color: textSecondary,
        margin: 12,
        hideOverlap: true,
        interval: isLong ? "auto" : 0,
      },
      splitLine: { show: false },
    },
    yAxis: {
      type: "value",
      minInterval: 1,
      axisLine: { show: false },
      axisTick: { show: false },
      splitLine: { lineStyle: { type: "dashed", color: colorWithAlpha(borderLighter, 0.75) } },
      axisLabel: { fontSize: 11, color: textSecondary },
    },
    series: [
      {
        name: "浏览量",
        type: "line",
        data: pvList,
        smooth: 0.4,
        symbol: "circle",
        symbolSize: 7,
        showSymbol: false,
        emphasis: { focus: "series", scale: 1.2 },
        lineStyle: {
          color: primary,
          width: 2.6,
          shadowColor: colorWithAlpha(primary, 0.25),
          shadowBlur: 10,
          shadowOffsetY: 6,
        },
        itemStyle: { color: primary, borderColor: bgOverlay, borderWidth: 2 },
        areaStyle: {
          color: {
            type: "linear",
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: colorWithAlpha(primary, 0.22) },
              { offset: 0.55, color: colorWithAlpha(primary, 0.08) },
              { offset: 1, color: colorWithAlpha(primary, 0.01) },
            ],
          },
        },
      },
      {
        name: "访客数",
        type: "line",
        data: uvList,
        smooth: 0.4,
        symbol: "circle",
        symbolSize: 7,
        showSymbol: false,
        emphasis: { focus: "series", scale: 1.2 },
        lineStyle: { color: success, width: 2.2 },
        itemStyle: { color: success, borderColor: bgOverlay, borderWidth: 2 },
        areaStyle: {
          color: {
            type: "linear",
            x: 0,
            y: 0,
            x2: 0,
            y2: 1,
            colorStops: [
              { offset: 0, color: colorWithAlpha(success, 0.14) },
              { offset: 1, color: colorWithAlpha(success, 0.01) },
            ],
          },
        },
      },
    ],
  };
}

watch(
  visitTrend,
  (d) => {
    if (d) updateVisitTrendChartOptions(d);
  },
  { immediate: true, deep: true }
);

watch(
  () => [settingsStore.resolvedTheme, settingsStore.themeColors],
  () => {
    requestAnimationFrame(() => {
      if (visitTrend.value) updateVisitTrendChartOptions(visitTrend.value);
    });
  },
  { deep: true }
);

onMounted(() => {
  // 主题色可能在首帧后才写入 CSS 变量，挂载后补一次重绘
  requestAnimationFrame(() => {
    if (visitTrend.value) updateVisitTrendChartOptions(visitTrend.value);
  });
});
</script>

<!-- P2-2 巨型文件瘦身：样式原样外迁至 ./index.scss，@use 引入，scoped 编译语义不变。 -->
<style lang="scss" scoped>
@use "./index";
</style>
