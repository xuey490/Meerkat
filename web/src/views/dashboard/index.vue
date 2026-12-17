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
              <template v-else>尚未接入被监控主机，先前往服务器列表完成 Agent 接入与指标采集。</template>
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
          <span class="kpi__icon"><el-icon :size="17"><Monitor /></el-icon></span>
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
          <span><i class="dot dot--success" />在线 {{ monitorOverview.online }}</span>
          <span><i class="dot dot--warning" />疑似 {{ monitorOverview.suspect }}</span>
          <span><i class="dot dot--muted" />离线 {{ monitorOverview.offline }}</span>
        </div>
        <div class="kpi__foot">
          Telegraf 异常 {{ telegrafIssue }} · 队列积压 {{ queueIssue }} 台
        </div>
      </article>

      <article class="kpi" style="--accent: var(--el-color-danger)" @click="go('/monitor/alerts')">
        <div class="kpi__top">
          <span class="kpi__icon"><el-icon :size="17"><Bell /></el-icon></span>
          <span class="kpi__label">活跃告警</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ alertsTotal }}</strong>
          <span class="kpi__unit">条</span>
          <span class="kpi__tag">待确认 {{ alertStats.unacked }}</span>
        </div>
        <div class="kpi__meta">
          <span><i class="dot dot--danger" />严重 {{ alertStats.critical }}</span>
          <span><i class="dot dot--warning" />警告 {{ alertStats.warning }}</span>
        </div>
        <div class="kpi__foot">
          已确认 {{ alertStats.acked }} 条 · 点击查看详情
        </div>
      </article>

      <article class="kpi" style="--accent: var(--el-color-warning)" @click="go('/security/overview')">
        <div class="kpi__top">
          <span class="kpi__icon"><el-icon :size="17"><Lock /></el-icon></span>
          <span class="kpi__label">安全评分</span>
        </div>
        <div class="kpi__value-row">
          <strong class="kpi__value">{{ securityOverview.total }}</strong>
          <span class="kpi__unit">/ 100</span>
          <span class="kpi__tag" :class="`is-${scoreTone}`">{{ securityOverview.grade || "未评分" }}</span>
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

      <article class="kpi" style="--accent: var(--dash-violet)" @click="go('/monitor/event-center')">
        <div class="kpi__top">
          <span class="kpi__icon"><el-icon :size="17"><Tickets /></el-icon></span>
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
          <span class="kpi__icon"><el-icon :size="17"><Operation /></el-icon></span>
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
          <span class="kpi__icon"><el-icon :size="17"><View /></el-icon></span>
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
            <span class="panel__icon"><el-icon :size="16"><TrendCharts /></el-icon></span>
            <div>
              <h3 class="panel__title">访问趋势</h3>
              <p class="panel__sub">页面浏览量与独立访客变化</p>
            </div>
          </div>
          <div class="panel__tools">
            <div class="chart-legend">
              <span class="chart-legend__item">
                <i class="legend-dot legend-dot--pv" />今日浏览量 {{ visitOverview.todayPvCount }}
              </span>
              <span class="chart-legend__item">
                <i class="legend-dot legend-dot--uv" />今日访客 {{ visitOverview.todayUvCount }}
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
            <span class="panel__icon"><el-icon :size="16"><Lock /></el-icon></span>
            <div>
              <h3 class="panel__title">安全态势</h3>
              <p class="panel__sub">主机安全五维评分与模块得分</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/security/overview')">
            安全中心 <el-icon :size="12"><ArrowRight /></el-icon>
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
              <p class="security-score__time">更新于 {{ relativeTime(securityOverview.scoredAt) }}</p>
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
                <span class="module-row__score"><b>{{ m.score }}</b> / {{ m.max }}</span>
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
            <span><el-icon :size="13"><Aim /></el-icon> 体检覆盖 {{ securityAgents.scanned }} / {{ securityAgents.total }} 台</span>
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
            <span class="panel__icon"><el-icon :size="16"><Monitor /></el-icon></span>
            <div>
              <h3 class="panel__title">主机资源态势</h3>
              <p class="panel__sub">内存 · 负载 · 进程 · 端口 · 上报队列</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/agents')">
            全部主机 <el-icon :size="12"><ArrowRight /></el-icon>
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
            <span class="panel__icon"><el-icon :size="16"><Bell /></el-icon></span>
            <div>
              <h3 class="panel__title">活跃告警</h3>
              <p class="panel__sub">按级别与触发时间排序</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/alerts')">
            告警中心 <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="alert-list">
          <div
            v-for="a in topAlerts"
            :key="a.id"
            class="alert-row"
            @click="go('/monitor/alerts')"
          >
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
          <span>严重 {{ alertStats.critical }} · 警告 {{ alertStats.warning }} · 待确认 {{ alertStats.unacked }}</span>
        </div>
      </article>
    </section>

    <!-- 事件中心 + 变更管理 + 计划任务/系统动态 -->
    <section class="grid-bottom">
      <article class="panel panel--events">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon"><el-icon :size="16"><Tickets /></el-icon></span>
            <div>
              <h3 class="panel__title">事件中心</h3>
              <p class="panel__sub">信号聚合 · 事件处置 · 策略响应</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/event-center')">
            事件中心 <el-icon :size="12"><ArrowRight /></el-icon>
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
            <span class="bar-row__value"><b>{{ f.open }}</b> / {{ f.total }}</span>
          </div>
          <div v-if="!eventFamilyBars.length" class="empty-tip">暂无事件数据</div>
        </div>
        <div class="sub-block">
          <div class="sub-block__head">
            <span>待处置事件</span>
            <span class="run-state">
              <i class="dot" :class="`dot--${eventRunTone}`" />{{ eventRunState }}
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
          <span>待处置 {{ eventStats.incidentsOpen }} · 已接管 {{ eventStats.byStatus?.taken_over ?? 0 }}</span>
          <span>已忽略 {{ eventStats.byStatus?.ignored ?? 0 }} · 累计 {{ eventStats.incidentsTotal }}</span>
        </div>
      </article>

      <article class="panel panel--changes">
        <header class="panel__head">
          <div class="panel__title-wrap">
            <span class="panel__icon"><el-icon :size="16"><Operation /></el-icon></span>
            <div>
              <h3 class="panel__title">变更管理</h3>
              <p class="panel__sub">配置 · 软件包 · 服务 · 账号 · 防火墙 · 定时任务</p>
            </div>
          </div>
          <button class="panel__link" type="button" @click="go('/monitor/change')">
            变更管理 <el-icon :size="12"><ArrowRight /></el-icon>
          </button>
        </header>
        <div class="change-top">
          <div class="change-total">
            <span>累计变更</span>
            <strong>{{ changeTotal }}</strong>
          </div>
          <span v-if="changeSuspicious > 0" class="level-pill is-danger">可疑 {{ changeSuspicious }}</span>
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
            <i class="dot" :class="`dot--${v.key}`" />{{ v.label }}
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
                <span class="job-status" :class="`is-${j.lastStatusTone}`">{{ j.lastStatusLabel }}</span>
                <span class="job-row__time">{{ j.lastRunText }}</span>
              </div>
            </div>
            <el-empty v-if="!jobRows.length" description="暂无计划任务" :image-size="56" />
          </div>
          <div class="panel__foot">
            <span>已启用 {{ enabledJobCount }} / {{ jobRows.length }} 项</span>
            <button class="foot-link" type="button" @click="go('/monitor/job')">
              任务日志 <el-icon :size="11"><ArrowRight /></el-icon>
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
              操作日志 <el-icon :size="11"><ArrowRight /></el-icon>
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

<style lang="scss" scoped>
.dash {
  --dash-violet: #6c5ce7;
  --dash-teal: #0d9488;
  --dash-radius: 14px;
  --dash-gap: 14px;

  display: flex;
  flex-direction: column;
  gap: var(--dash-gap);
  min-height: 100%;
  padding: 14px;
  background: var(--page-bg);
}

:global(html.dark) .dash {
  --dash-violet: #a78bfa;
  --dash-teal: #2dd4bf;
}

.sep {
  opacity: 0.45;
}

.dot {
  display: inline-block;
  flex-shrink: 0;
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: var(--el-text-color-placeholder);

  &--success,
  &--normal {
    background: var(--el-color-success);
  }

  &--warning,
  &--unclear {
    background: var(--el-color-warning);
  }

  &--danger,
  &--suspicious {
    background: var(--el-color-danger);
  }

  &--primary {
    background: var(--el-color-primary);
  }

  &--muted {
    background: var(--el-text-color-placeholder);
  }
}

// ============ 顶部 Hero ============
.hero {
  position: relative;
  padding: 20px 22px 14px;
  overflow: hidden;
  background:
    radial-gradient(
      560px 220px at 90% -40%,
      color-mix(in srgb, var(--el-color-primary) 22%, transparent),
      transparent 72%
    ),
    radial-gradient(
      420px 200px at 2% 130%,
      color-mix(in srgb, var(--dash-violet) 15%, transparent),
      transparent 72%
    ),
    linear-gradient(
      120deg,
      color-mix(in srgb, var(--el-color-primary) 7%, var(--el-bg-color-overlay)),
      var(--el-bg-color-overlay) 58%
    );
  border: 1px solid var(--card-border);
  border-radius: var(--dash-radius);
  box-shadow: var(--card-shadow);
  animation: dashRise 0.5s cubic-bezier(0.22, 1, 0.36, 1) both;

  &::after {
    position: absolute;
    inset: 0;
    pointer-events: none;
    content: "";
    background-image: radial-gradient(
      color-mix(in srgb, var(--el-text-color-primary) 10%, transparent) 1px,
      transparent 1px
    );
    background-size: 18px 18px;
    opacity: 0.45;
    mask-image: linear-gradient(100deg, transparent 25%, #000 100%);
  }

  &__orb {
    position: absolute;
    pointer-events: none;
    border-radius: 50%;
    filter: blur(8px);

    &--a {
      top: -70px;
      right: 12%;
      width: 180px;
      height: 180px;
      background: color-mix(in srgb, var(--el-color-primary) 16%, transparent);
    }

    &--b {
      bottom: -90px;
      left: 18%;
      width: 200px;
      height: 200px;
      background: color-mix(in srgb, var(--dash-teal) 10%, transparent);
    }
  }

  &__main {
    position: relative;
    z-index: 1;
    display: flex;
    flex-wrap: wrap;
    gap: 16px;
    align-items: center;
    justify-content: space-between;
  }

  &__identity {
    display: flex;
    flex: 1;
    gap: 14px;
    align-items: center;
    min-width: 280px;
  }

  &__avatar {
    display: flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    width: 50px;
    height: 50px;
    overflow: hidden;
    color: var(--el-color-primary);
    background: color-mix(in srgb, var(--el-color-primary) 14%, var(--el-bg-color-overlay));
    border: 2px solid color-mix(in srgb, var(--el-color-primary) 28%, transparent);
    border-radius: 50%;
    box-shadow: 0 6px 18px color-mix(in srgb, var(--el-color-primary) 22%, transparent);

    img {
      width: 100%;
      height: 100%;
      object-fit: cover;
    }
  }

  &__text {
    min-width: 0;
  }

  &__title-row {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
  }

  &__greeting {
    margin: 0;
    font-size: 22px;
    font-weight: 650;
    line-height: 1.25;
    color: var(--el-text-color-primary);
    letter-spacing: 0.2px;
  }

  &__date {
    padding: 2px 9px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    background: color-mix(in srgb, var(--el-bg-color-overlay) 72%, transparent);
    border: 1px solid var(--card-border);
    border-radius: 999px;
  }

  &__summary {
    margin: 7px 0 0;
    font-size: 13px;
    line-height: 1.6;
    color: var(--el-text-color-regular);

    strong {
      margin: 0 2px;
      font-size: 14px;
      font-weight: 700;
      font-variant-numeric: tabular-nums;

      &.is-primary {
        color: var(--el-color-primary);
      }
      &.is-success {
        color: var(--el-color-success);
      }
      &.is-warning {
        color: var(--el-color-warning);
      }
      &.is-danger {
        color: var(--el-color-danger);
      }
      &.is-violet {
        color: var(--dash-violet);
      }
    }
  }

  &__actions {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
  }

  &__updated {
    font-size: 12px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }

  &__footer {
    position: relative;
    z-index: 1;
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
    justify-content: space-between;
    padding-top: 14px;
    margin-top: 16px;
    border-top: 1px dashed color-mix(in srgb, var(--card-border) 90%, transparent);
  }

  &__nav {
    display: flex;
    flex-wrap: wrap;
    gap: 8px;
  }

  &__social {
    display: flex;
    gap: 6px;
    align-items: center;
  }
}

.live-pill {
  display: inline-flex;
  gap: 7px;
  align-items: center;
  height: 28px;
  padding: 0 11px;
  font-size: 12px;
  font-weight: 500;
  color: var(--el-text-color-secondary);
  background: color-mix(in srgb, var(--el-bg-color-overlay) 78%, transparent);
  border: 1px solid var(--card-border);
  border-radius: 999px;

  &__dot {
    width: 7px;
    height: 7px;
    background: var(--el-text-color-placeholder);
    border-radius: 50%;
  }

  &.is-on {
    color: var(--el-color-success);
    border-color: color-mix(in srgb, var(--el-color-success) 28%, var(--card-border));

    .live-pill__dot {
      background: var(--el-color-success);
      animation: livePulse 1.8s ease-out infinite;
    }
  }
}

.icon-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  color: var(--el-text-color-secondary);
  cursor: pointer;
  background: color-mix(in srgb, var(--el-bg-color-overlay) 78%, transparent);
  border: 1px solid var(--card-border);
  border-radius: 9px;
  transition:
    color 0.18s,
    border-color 0.18s,
    background-color 0.18s;

  &:hover:not(:disabled) {
    color: var(--el-color-primary);
    background: color-mix(in srgb, var(--el-color-primary) 8%, var(--el-bg-color-overlay));
    border-color: color-mix(in srgb, var(--el-color-primary) 32%, var(--card-border));
  }

  &:disabled {
    cursor: default;
    opacity: 0.7;
  }
}

.quick-chip {
  display: inline-flex;
  gap: 6px;
  align-items: center;
  height: 30px;
  padding: 0 11px;
  font-size: 12px;
  color: var(--el-text-color-regular);
  cursor: pointer;
  background: color-mix(in srgb, var(--el-bg-color-overlay) 70%, transparent);
  border: 1px solid var(--card-border);
  border-radius: 9px;
  transition:
    color 0.18s,
    border-color 0.18s,
    background-color 0.18s,
    transform 0.18s;

  .el-icon {
    color: var(--el-text-color-secondary);
    transition: color 0.18s;
  }

  &:hover {
    color: var(--el-color-primary);
    background: color-mix(in srgb, var(--el-color-primary) 8%, var(--el-bg-color-overlay));
    border-color: color-mix(in srgb, var(--el-color-primary) 30%, var(--card-border));
    transform: translateY(-1px);

    .el-icon {
      color: var(--el-color-primary);
    }
  }
}

.social-link {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 28px;
  height: 28px;
  color: var(--el-text-color-secondary);
  border: 1px solid transparent;
  border-radius: 8px;
  transition:
    color 0.18s,
    background-color 0.18s;

  [class^="i-svg:"] {
    width: 15px;
    height: 15px;
    color: currentcolor;
  }

  &:hover {
    color: var(--el-text-color-primary);
    background: var(--el-fill-color-light);
  }
}

// ============ KPI ============
.kpi-grid {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: var(--dash-gap);
  animation: dashRise 0.5s cubic-bezier(0.22, 1, 0.36, 1) 0.05s both;
}

.kpi {
  --accent: var(--el-color-primary);

  position: relative;
  display: flex;
  flex-direction: column;
  gap: 9px;
  min-width: 0;
  padding: 15px 15px 13px;
  overflow: hidden;
  cursor: pointer;
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--card-border);
  border-radius: var(--dash-radius);
  box-shadow: var(--card-shadow);
  transition:
    border-color 0.2s ease,
    box-shadow 0.2s ease,
    transform 0.2s ease;

  &::before {
    position: absolute;
    top: 0;
    right: 15px;
    left: 15px;
    height: 2px;
    content: "";
    background: linear-gradient(90deg, var(--accent), transparent 88%);
    border-radius: 0 0 2px 2px;
    opacity: 0.8;
  }

  &:hover {
    border-color: color-mix(in srgb, var(--accent) 36%, var(--card-border));
    box-shadow: var(--card-shadow-hover);
    transform: translateY(-2px);
  }

  &__top {
    display: flex;
    gap: 8px;
    align-items: center;
    min-width: 0;
  }

  &__icon {
    display: inline-flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    color: var(--accent);
    background: color-mix(in srgb, var(--accent) 13%, transparent);
    border-radius: 9px;
  }

  &__label {
    flex: 1;
    min-width: 0;
    overflow: hidden;
    font-size: 12.5px;
    font-weight: 500;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__tag {
    display: inline-flex;
    flex-shrink: 0;
    gap: 2px;
    align-self: center;
    align-items: center;
    padding: 2px 7px;
    margin-left: auto;
    font-size: 11px;
    font-weight: 600;
    color: var(--accent);
    background: color-mix(in srgb, var(--accent) 10%, transparent);
    border-radius: 999px;
    font-variant-numeric: tabular-nums;

    &.is-success {
      color: var(--el-color-success);
      background: color-mix(in srgb, var(--el-color-success) 11%, transparent);
    }
    &.is-warning {
      color: var(--el-color-warning);
      background: color-mix(in srgb, var(--el-color-warning) 12%, transparent);
    }
    &.is-danger {
      color: var(--el-color-danger);
      background: color-mix(in srgb, var(--el-color-danger) 11%, transparent);
    }
    &.is-primary {
      color: var(--el-color-primary);
      background: color-mix(in srgb, var(--el-color-primary) 11%, transparent);
    }
    &.is-info {
      color: var(--el-text-color-secondary);
      background: var(--el-fill-color-light);
    }
  }

  &__value-row {
    display: flex;
    gap: 6px;
    align-items: baseline;
    margin-top: 1px;
  }

  &__value {
    font-size: 27px;
    font-weight: 700;
    line-height: 1.1;
    color: var(--el-text-color-primary);
    letter-spacing: -0.5px;
    font-variant-numeric: tabular-nums;
  }

  &__unit {
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  &__bar {
    display: flex;
    gap: 2px;
    height: 5px;
    overflow: hidden;
    background: var(--el-fill-color-light);
    border-radius: 999px;
  }

  &__bar-seg {
    height: 100%;
    border-radius: 999px;
    transition: width 0.7s cubic-bezier(0.22, 1, 0.36, 1);

    &.is-online {
      background: var(--el-color-success);
    }
    &.is-suspect {
      background: var(--el-color-warning);
    }
    &.is-offline {
      background: color-mix(in srgb, var(--el-text-color-placeholder) 45%, transparent);
    }
  }

  &__meta {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;

    span {
      display: inline-flex;
      gap: 4px;
      align-items: center;
      white-space: nowrap;
    }
  }

  &__foot {
    padding-top: 8px;
    margin-top: auto;
    overflow: hidden;
    font-size: 11px;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
    border-top: 1px dashed var(--el-border-color-lighter);
  }
}

// ============ 通用面板 ============
.panel {
  --panel-accent: var(--el-color-primary);

  position: relative;
  display: flex;
  flex-direction: column;
  min-width: 0;
  overflow: hidden;
  background: var(--el-bg-color-overlay);
  border: 1px solid var(--card-border);
  border-radius: var(--dash-radius);
  box-shadow: var(--card-shadow);
  transition: border-color 0.2s ease;

  &:hover {
    border-color: var(--card-border-hover);
  }

  &--security {
    --panel-accent: var(--el-color-warning);
  }

  &--events {
    --panel-accent: var(--dash-violet);
  }

  &--changes {
    --panel-accent: var(--dash-teal);
  }

  &--jobs {
    --panel-accent: var(--el-color-primary);
  }

  &__head {
    display: flex;
    flex-wrap: wrap;
    gap: 10px;
    align-items: center;
    justify-content: space-between;
    padding: 15px 18px 12px;
  }

  &__title-wrap {
    display: flex;
    gap: 10px;
    align-items: center;
    min-width: 0;
  }

  &__icon {
    display: inline-flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    width: 32px;
    height: 32px;
    color: var(--panel-accent);
    background: color-mix(in srgb, var(--panel-accent) 12%, transparent);
    border-radius: 10px;
  }

  &__title {
    margin: 0;
    font-size: 14.5px;
    font-weight: 650;
    line-height: 1.3;
    color: var(--el-text-color-primary);
  }

  &__sub {
    margin: 2px 0 0;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
  }

  &__link {
    display: inline-flex;
    gap: 2px;
    align-items: center;
    padding: 4px 7px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    cursor: pointer;
    background: none;
    border: none;
    border-radius: 7px;
    transition:
      color 0.18s,
      background-color 0.18s;

    &:hover {
      color: var(--panel-accent);
      background: color-mix(in srgb, var(--panel-accent) 8%, transparent);
    }
  }

  &__body {
    padding: 0 18px 16px;

    &--chart {
      padding: 0 10px 12px 12px;
    }
  }

  &__tools {
    display: flex;
    flex-wrap: wrap;
    gap: 12px;
    align-items: center;
  }

  &__foot {
    display: flex;
    flex-wrap: wrap;
    gap: 6px 12px;
    justify-content: space-between;
    padding: 10px 18px;
    margin-top: auto;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
    background: color-mix(in srgb, var(--el-fill-color-light) 55%, transparent);
    border-top: 1px solid var(--el-border-color-lighter);
    font-variant-numeric: tabular-nums;
  }
}

.foot-link {
  display: inline-flex;
  gap: 2px;
  align-items: center;
  padding: 0;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  cursor: pointer;
  background: none;
  border: none;
  transition: color 0.18s;

  &:hover {
    color: var(--el-color-primary);
  }
}

// ============ 布局栅格 ============
.grid-charts {
  display: grid;
  grid-template-columns: minmax(0, 1.95fr) minmax(320px, 1fr);
  gap: var(--dash-gap);
  animation: dashRise 0.5s cubic-bezier(0.22, 1, 0.36, 1) 0.1s both;
}

.grid-ops {
  display: grid;
  grid-template-columns: minmax(0, 1.55fr) minmax(340px, 1fr);
  gap: var(--dash-gap);
  animation: dashRise 0.5s cubic-bezier(0.22, 1, 0.36, 1) 0.15s both;
}

.grid-bottom {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--dash-gap);
  animation: dashRise 0.5s cubic-bezier(0.22, 1, 0.36, 1) 0.2s both;
}

// ============ 访问趋势 ============
.chart-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;

  &__item {
    display: inline-flex;
    gap: 5px;
    align-items: center;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }
}

.legend-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;

  &--pv {
    background: var(--el-color-primary);
  }

  &--uv {
    background: var(--el-color-success);
  }
}

.seg-toggle {
  display: inline-flex;
  padding: 3px;
  background: var(--el-fill-color-light);
  border-radius: 9px;

  button {
    padding: 4px 10px;
    font-size: 12px;
    color: var(--el-text-color-secondary);
    cursor: pointer;
    background: transparent;
    border: none;
    border-radius: 7px;
    transition:
      color 0.18s,
      background-color 0.18s,
      box-shadow 0.18s;

    &:hover {
      color: var(--el-text-color-primary);
    }

    &.is-active {
      font-weight: 600;
      color: var(--el-color-primary);
      background: var(--el-bg-color-overlay);
      box-shadow: 0 1px 3px rgb(15 23 42 / 12%);
    }
  }

  &--sm button {
    padding: 3px 9px;
    font-size: 11.5px;
  }
}

.trend-stats {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 4px;
  padding: 2px 18px 10px;
}

.trend-stat {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  padding-left: 14px;
  border-left: 1px solid var(--el-border-color-lighter);

  &:first-child {
    padding-left: 0;
    border-left: none;
  }

  span {
    overflow: hidden;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  strong {
    display: inline-flex;
    gap: 2px;
    align-items: center;
    font-size: 18px;
    font-weight: 650;
    line-height: 1.2;
    color: var(--el-text-color-primary);
    font-variant-numeric: tabular-nums;

    &.is-success {
      color: var(--el-color-success);
    }
    &.is-danger {
      color: var(--el-color-danger);
    }
    &.is-info {
      color: var(--el-text-color-secondary);
    }
  }
}

// ============ 安全态势 ============
.security-body {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 14px;
  padding: 2px 18px 16px;
}

.security-score {
  display: flex;
  gap: 16px;
  align-items: center;

  &__meta {
    display: flex;
    flex-direction: column;
    gap: 6px;
    min-width: 0;

    p {
      margin: 0;
      font-size: 11.5px;
      line-height: 1.55;
      color: var(--el-text-color-secondary);
    }
  }

  &__time {
    opacity: 0.9;
  }
}

.score-ring {
  --ring-color: var(--el-color-primary);

  position: relative;
  flex-shrink: 0;
  width: 118px;
  height: 118px;

  svg {
    width: 100%;
    height: 100%;
    overflow: visible;
    transform: rotate(-90deg);
  }

  &__track {
    fill: none;
    stroke: var(--el-fill-color-light);
    stroke-width: 9;
  }

  &__bar {
    fill: none;
    stroke: var(--ring-color);
    stroke-width: 9;
    stroke-linecap: round;
    filter: drop-shadow(0 0 6px color-mix(in srgb, var(--ring-color) 35%, transparent));
    transition:
      stroke-dashoffset 0.9s cubic-bezier(0.22, 1, 0.36, 1),
      stroke 0.3s ease;
  }

  &__center {
    position: absolute;
    inset: 0;
    display: flex;
    flex-direction: column;
    gap: 3px;
    align-items: center;
    justify-content: center;

    strong {
      font-size: 30px;
      font-weight: 700;
      line-height: 1;
      color: var(--el-text-color-primary);
      letter-spacing: -1px;
      font-variant-numeric: tabular-nums;
    }

    span {
      font-size: 11px;
      color: var(--el-text-color-secondary);
    }
  }
}

.grade-pill {
  align-self: flex-start;
  padding: 3px 11px;
  font-size: 12px;
  font-weight: 600;
  border-radius: 999px;

  &.is-success {
    color: var(--el-color-success);
    background: color-mix(in srgb, var(--el-color-success) 12%, transparent);
  }
  &.is-primary {
    color: var(--el-color-primary);
    background: color-mix(in srgb, var(--el-color-primary) 12%, transparent);
  }
  &.is-warning {
    color: var(--el-color-warning);
    background: color-mix(in srgb, var(--el-color-warning) 14%, transparent);
  }
  &.is-danger {
    color: var(--el-color-danger);
    background: color-mix(in srgb, var(--el-color-danger) 12%, transparent);
  }
}

.security-modules {
  display: flex;
  flex-direction: column;
  gap: 10px;
}

.module-row {
  &__meta {
    display: flex;
    gap: 10px;
    align-items: baseline;
    justify-content: space-between;
    margin-bottom: 5px;
    font-size: 12px;
  }

  &__label {
    color: var(--el-text-color-regular);
  }

  &__score {
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;

    b {
      font-size: 13px;
      font-weight: 650;
      color: var(--el-text-color-primary);
    }
  }

  &__track {
    height: 6px;
    overflow: hidden;
    background: var(--el-fill-color-light);
    border-radius: 999px;
  }

  &__bar {
    display: block;
    height: 100%;
    border-radius: inherit;
    transition: width 0.8s cubic-bezier(0.22, 1, 0.36, 1);

    &.is-success {
      background: linear-gradient(
        90deg,
        var(--el-color-success),
        color-mix(in srgb, var(--el-color-success) 60%, transparent)
      );
    }
    &.is-warning {
      background: linear-gradient(
        90deg,
        var(--el-color-warning),
        color-mix(in srgb, var(--el-color-warning) 60%, transparent)
      );
    }
    &.is-danger {
      background: linear-gradient(
        90deg,
        var(--el-color-danger),
        color-mix(in srgb, var(--el-color-danger) 60%, transparent)
      );
    }
  }
}

.security-foot {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 12px;
  align-items: center;
  justify-content: space-between;
  padding-top: 11px;
  margin-top: auto;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  border-top: 1px dashed var(--el-border-color-lighter);
  font-variant-numeric: tabular-nums;

  span {
    display: inline-flex;
    gap: 4px;
    align-items: center;
  }
}

// ============ 主机资源 ============
.host-list {
  display: flex;
  flex: 1;
  flex-direction: column;
  gap: 10px;
  padding: 2px 18px 16px;
}

.host-row {
  display: flex;
  gap: 16px;
  align-items: center;
  padding: 12px 14px;
  cursor: pointer;
  background: color-mix(in srgb, var(--el-fill-color-extra-light) 72%, transparent);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 11px;
  transition:
    border-color 0.2s ease,
    background-color 0.2s ease,
    transform 0.2s ease;

  &:hover {
    background: color-mix(in srgb, var(--el-color-primary) 4%, var(--el-bg-color-overlay));
    border-color: color-mix(in srgb, var(--el-color-primary) 32%, var(--el-border-color-lighter));
    transform: translateX(2px);
  }

  &.is-offline {
    opacity: 0.74;
  }

  &__main {
    display: flex;
    flex: 1.35;
    flex-direction: column;
    gap: 6px;
    min-width: 0;
  }

  &__title {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    align-items: center;
    min-width: 0;
  }

  &__name {
    max-width: 100%;
    overflow: hidden;
    font-size: 13.5px;
    font-weight: 650;
    color: var(--el-text-color-primary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__sub {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
    align-items: center;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
  }

  &__mem {
    display: flex;
    flex-direction: column;
    gap: 4px;
    margin-top: 1px;
  }

  &__mem-head {
    display: flex;
    gap: 10px;
    align-items: center;
    justify-content: space-between;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;

    span:first-child {
      font-weight: 500;
      color: var(--el-text-color-regular);
    }
  }

  &__stats {
    display: grid;
    flex: 1;
    grid-template-columns: repeat(4, minmax(0, 1fr));
    gap: 6px;
  }
}

.status-dot {
  flex-shrink: 0;
  width: 8px;
  height: 8px;
  border-radius: 50%;

  &.is-success {
    background: var(--el-color-success);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--el-color-success) 18%, transparent);
  }
  &.is-warning {
    background: var(--el-color-warning);
    box-shadow: 0 0 0 3px color-mix(in srgb, var(--el-color-warning) 18%, transparent);
  }
  &.is-danger {
    background: var(--el-color-danger);
  }
  &.is-muted {
    background: var(--el-text-color-placeholder);
  }
}

.mini-pill {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  padding: 1px 6px;
  font-size: 10.5px;
  line-height: 1.5;
  color: var(--el-text-color-secondary);
  background: var(--el-fill-color-light);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 5px;

  &--soft {
    background: transparent;
    border-color: transparent;
  }

  &--danger {
    color: var(--el-color-danger);
    background: color-mix(in srgb, var(--el-color-danger) 10%, transparent);
    border-color: transparent;
  }
}

.meter {
  height: 6px;
  overflow: hidden;
  background: var(--el-fill-color-light);
  border-radius: 999px;

  &__bar {
    display: block;
    height: 100%;
    border-radius: inherit;
    transition: width 0.8s cubic-bezier(0.22, 1, 0.36, 1);

    &.is-primary {
      background: linear-gradient(
        90deg,
        var(--el-color-primary),
        color-mix(in srgb, var(--el-color-primary) 55%, transparent)
      );
    }
    &.is-warning {
      background: linear-gradient(
        90deg,
        var(--el-color-warning),
        color-mix(in srgb, var(--el-color-warning) 55%, transparent)
      );
    }
    &.is-danger {
      background: linear-gradient(
        90deg,
        var(--el-color-danger),
        color-mix(in srgb, var(--el-color-danger) 55%, transparent)
      );
    }
  }
}

.host-stat {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
  padding-left: 10px;
  border-left: 1px solid var(--el-border-color-lighter);

  span {
    overflow: hidden;
    font-size: 11px;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  strong {
    overflow: hidden;
    font-size: 13.5px;
    font-weight: 650;
    color: var(--el-text-color-primary);
    text-overflow: ellipsis;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;

    &.is-warning {
      color: var(--el-color-warning);
    }
  }
}

// ============ 活跃告警 ============
.alert-list {
  display: flex;
  flex: 1;
  flex-direction: column;
  padding: 2px 18px 8px;
}

.alert-row {
  display: flex;
  gap: 11px;
  align-items: flex-start;
  padding: 11px 8px;
  margin: 0 -8px;
  cursor: pointer;
  border-radius: 10px;
  transition: background-color 0.16s ease;

  & + & {
    border-top: 1px solid var(--el-border-color-lighter);
    border-radius: 0 0 10px 10px;
  }

  &:first-child {
    border-radius: 10px 10px 0 0;
  }

  &:hover {
    background: color-mix(in srgb, var(--el-color-primary) 5%, transparent);
  }

  &__icon {
    display: inline-flex;
    flex-shrink: 0;
    align-items: center;
    justify-content: center;
    width: 30px;
    height: 30px;
    border-radius: 9px;

    &.is-danger {
      color: var(--el-color-danger);
      background: color-mix(in srgb, var(--el-color-danger) 12%, transparent);
    }
    &.is-warning {
      color: var(--el-color-warning);
      background: color-mix(in srgb, var(--el-color-warning) 14%, transparent);
    }
  }

  &__body {
    flex: 1;
    min-width: 0;
  }

  &__title {
    display: -webkit-box;
    overflow: hidden;
    font-size: 12.8px;
    font-weight: 500;
    line-height: 1.45;
    color: var(--el-text-color-regular);
    -webkit-line-clamp: 1;
    -webkit-box-orient: vertical;
  }

  &__sub {
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
    align-items: center;
    margin-top: 3px;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
  }

  &__side {
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    gap: 5px;
    align-items: flex-end;
  }
}

.level-pill {
  display: inline-flex;
  flex-shrink: 0;
  align-items: center;
  padding: 2px 7px;
  font-size: 10.5px;
  font-weight: 600;
  line-height: 1.5;
  border-radius: 999px;

  &.is-danger {
    color: var(--el-color-danger);
    background: color-mix(in srgb, var(--el-color-danger) 12%, transparent);
  }
  &.is-warning {
    color: var(--el-color-warning);
    background: color-mix(in srgb, var(--el-color-warning) 14%, transparent);
  }
  &.is-primary {
    color: var(--el-color-primary);
    background: color-mix(in srgb, var(--el-color-primary) 12%, transparent);
  }
  &.is-info {
    color: var(--el-text-color-secondary);
    background: var(--el-fill-color-light);
  }
}

.ack-text {
  font-size: 11px;
  color: var(--el-color-warning);

  &.is-acked {
    color: var(--el-text-color-secondary);
  }
}

// ============ 底部三栏 ============
.mini-stats {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  padding: 0 18px 14px;
}

.mini-stat {
  display: flex;
  flex-direction: column;
  gap: 4px;
  padding: 10px 12px;
  background: color-mix(in srgb, var(--el-fill-color-light) 60%, transparent);
  border: 1px solid var(--el-border-color-lighter);
  border-radius: 10px;

  span {
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
  }

  strong {
    font-size: 19px;
    font-weight: 700;
    line-height: 1.2;
    color: var(--el-text-color-primary);
    font-variant-numeric: tabular-nums;
  }

  &:nth-child(1) strong {
    color: var(--dash-violet);
  }

  &:nth-child(2) strong {
    color: var(--el-color-primary);
  }

  &:nth-child(3) strong {
    color: var(--dash-teal);
  }
}

.sub-block {
  padding: 0 18px 14px;

  & + & {
    padding-top: 12px;
    border-top: 1px dashed var(--el-border-color-lighter);
  }

  &__head {
    display: flex;
    gap: 10px;
    align-items: center;
    justify-content: space-between;
    margin-bottom: 9px;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);

    > span:first-child {
      font-size: 12px;
      font-weight: 600;
      color: var(--el-text-color-regular);
    }
  }
}

.run-state {
  display: inline-flex;
  gap: 5px;
  align-items: center;
}

.bar-row {
  display: flex;
  gap: 10px;
  align-items: center;

  & + & {
    margin-top: 8px;
  }

  &__label {
    flex-shrink: 0;
    width: 64px;
    overflow: hidden;
    font-size: 12px;
    color: var(--el-text-color-regular);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__track {
    flex: 1;
    height: 6px;
    min-width: 0;
    overflow: hidden;
    background: var(--el-fill-color-light);
    border-radius: 999px;
  }

  &__bar {
    display: block;
    height: 100%;
    border-radius: inherit;
    transition: width 0.8s cubic-bezier(0.22, 1, 0.36, 1);

    &.is-violet {
      background: linear-gradient(
        90deg,
        var(--dash-violet),
        color-mix(in srgb, var(--dash-violet) 55%, transparent)
      );
    }

    &.is-teal {
      background: linear-gradient(
        90deg,
        var(--dash-teal),
        color-mix(in srgb, var(--dash-teal) 55%, transparent)
      );
    }
  }

  &__value {
    flex-shrink: 0;
    width: 62px;
    font-size: 11.5px;
    color: var(--el-text-color-secondary);
    text-align: right;
    font-variant-numeric: tabular-nums;

    b {
      font-weight: 600;
      color: var(--el-text-color-regular);
    }
  }
}

.incident-row {
  display: flex;
  gap: 8px;
  align-items: flex-start;
  padding: 6px 8px;
  margin: 0 -8px;
  cursor: pointer;
  border-radius: 8px;
  transition: background-color 0.16s ease;

  & + & {
    margin-top: 2px;
  }

  &:hover {
    background: color-mix(in srgb, var(--el-color-primary) 5%, transparent);
  }

  .level-pill {
    margin-top: 1px;
  }

  &__body {
    flex: 1;
    min-width: 0;
  }

  &__title {
    overflow: hidden;
    font-size: 12.5px;
    line-height: 1.45;
    color: var(--el-text-color-regular);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__sub {
    margin-top: 2px;
    overflow: hidden;
    font-size: 11px;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
  }
}

.empty-tip {
  padding: 10px 0;
  font-size: 12px;
  color: var(--el-text-color-secondary);
  text-align: center;
}

.change-top {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  align-items: center;
  padding: 0 18px 12px;
}

.change-total {
  display: flex;
  gap: 8px;
  align-items: baseline;
  margin-right: auto;

  span {
    font-size: 12px;
    color: var(--el-text-color-secondary);
  }

  strong {
    font-size: 26px;
    font-weight: 700;
    line-height: 1.1;
    color: var(--el-text-color-primary);
    letter-spacing: -0.5px;
    font-variant-numeric: tabular-nums;
  }
}

.chain-pill {
  display: inline-flex;
  gap: 4px;
  align-items: center;
  padding: 3px 8px;
  font-size: 11px;
  color: var(--el-text-color-secondary);
  background: var(--el-fill-color-light);
  border-radius: 999px;
  font-variant-numeric: tabular-nums;

  &.is-ok {
    color: var(--el-color-success);
    background: color-mix(in srgb, var(--el-color-success) 10%, transparent);
  }
}

.verdict-bar {
  display: flex;
  gap: 2px;
  height: 8px;
  margin: 0 18px 8px;
  overflow: hidden;
  background: var(--el-fill-color-light);
  border-radius: 999px;

  &__seg {
    height: 100%;
    border-radius: 999px;
    transition: width 0.8s cubic-bezier(0.22, 1, 0.36, 1);

    &.is-normal {
      background: var(--el-color-success);
    }
    &.is-unclear {
      background: var(--el-color-warning);
    }
    &.is-suspicious {
      background: var(--el-color-danger);
    }
  }
}

.verdict-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 6px 14px;
  padding: 0 18px 14px;
  font-size: 11.5px;
  color: var(--el-text-color-secondary);
  font-variant-numeric: tabular-nums;

  span {
    display: inline-flex;
    gap: 5px;
    align-items: center;
  }

  b {
    font-weight: 650;
    color: var(--el-text-color-regular);
  }
}

.kind-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 10px 16px;
}

.kind-item {
  min-width: 0;

  &__meta {
    display: flex;
    gap: 8px;
    align-items: baseline;
    justify-content: space-between;
    margin-bottom: 5px;
    font-size: 12px;

    span {
      overflow: hidden;
      color: var(--el-text-color-secondary);
      text-overflow: ellipsis;
      white-space: nowrap;
    }

    b {
      font-weight: 600;
      color: var(--el-text-color-regular);
      font-variant-numeric: tabular-nums;
    }
  }

  .bar-row__track {
    height: 5px;
  }
}

// ============ 计划任务 / 系统动态 ============
.job-list,
.log-list {
  display: flex;
  flex: 1;
  flex-direction: column;
  padding: 2px 18px 8px;
}

.job-row {
  display: flex;
  gap: 10px;
  align-items: center;
  padding: 9px 8px;
  margin: 0 -8px;
  cursor: pointer;
  border-radius: 9px;
  transition: background-color 0.16s ease;

  & + & {
    border-top: 1px solid var(--el-border-color-lighter);
    border-radius: 0 0 9px 9px;
  }

  &:first-child {
    border-radius: 9px 9px 0 0;
  }

  &:hover {
    background: color-mix(in srgb, var(--el-color-primary) 5%, transparent);
  }

  &__body {
    flex: 1;
    min-width: 0;
  }

  &__title {
    display: flex;
    gap: 6px;
    align-items: center;
    min-width: 0;
  }

  &__name {
    overflow: hidden;
    font-size: 12.8px;
    font-weight: 500;
    color: var(--el-text-color-regular);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__sub {
    display: flex;
    gap: 3px;
    align-items: center;
    margin-top: 2px;
    font-size: 11px;
    color: var(--el-text-color-secondary);
    font-variant-numeric: tabular-nums;
  }

  &__side {
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    gap: 3px;
    align-items: flex-end;
  }

  &__time {
    font-size: 11px;
    color: var(--el-text-color-secondary);
    white-space: nowrap;
  }
}

.job-status {
  font-size: 11.5px;
  font-weight: 600;

  &.is-success {
    color: var(--el-color-success);
  }
  &.is-danger {
    color: var(--el-color-danger);
  }
  &.is-muted {
    color: var(--el-text-color-secondary);
  }
}

.log-row {
  display: flex;
  gap: 9px;
  align-items: center;
  padding: 9px 0;

  & + & {
    border-top: 1px solid var(--el-border-color-lighter);
  }

  &__module {
    flex-shrink: 0;
    max-width: 64px;
    padding: 2px 6px;
    overflow: hidden;
    font-size: 10.5px;
    color: var(--el-text-color-secondary);
    text-overflow: ellipsis;
    white-space: nowrap;
    background: var(--el-fill-color-light);
    border-radius: 5px;
  }

  &__body {
    flex: 1;
    min-width: 0;
  }

  &__title {
    overflow: hidden;
    font-size: 12.5px;
    color: var(--el-text-color-regular);
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  &__sub {
    margin-top: 2px;
    font-size: 11px;
    color: var(--el-text-color-secondary);
  }
}

:deep(.el-empty) {
  padding: 16px 0;
}

:deep(.el-empty__description p) {
  font-size: 12px;
}

// ============ 动画 ============
.is-spinning {
  animation: spin 0.8s linear infinite;
}

@keyframes spin {
  to {
    transform: rotate(360deg);
  }
}

@keyframes livePulse {
  0% {
    box-shadow: 0 0 0 0 color-mix(in srgb, var(--el-color-success) 55%, transparent);
  }
  70% {
    box-shadow: 0 0 0 6px transparent;
  }
  100% {
    box-shadow: 0 0 0 0 transparent;
  }
}

@keyframes dashRise {
  from {
    opacity: 0;
    transform: translateY(10px);
  }
  to {
    opacity: 1;
    transform: translateY(0);
  }
}

// ============ 响应式 ============
@media (max-width: 1400px) {
  .kpi-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 1180px) {
  .grid-charts,
  .grid-ops {
    grid-template-columns: 1fr;
  }

  .grid-bottom {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .panel--jobs {
    grid-column: 1 / -1;
  }
}

@media (max-width: 820px) {
  .dash {
    padding: 10px;
    --dash-gap: 10px;
  }

  .kpi-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .grid-bottom {
    grid-template-columns: 1fr;
  }

  .panel--jobs {
    grid-column: auto;
  }

  .trend-stats {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px 4px;
  }

  .trend-stat:nth-child(4) {
    padding-left: 0;
    border-left: none;
  }

  .host-row {
    flex-direction: column;
    align-items: stretch;
    gap: 12px;
  }
}

@media (max-width: 560px) {
  .kpi-grid {
    grid-template-columns: 1fr;
  }

  .trend-stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .trend-stat:nth-child(4) {
    padding-left: 14px;
    border-left: 1px solid var(--el-border-color-lighter);
  }

  .host-row__stats {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }

  .kind-grid {
    grid-template-columns: 1fr;
  }

  .hero__greeting {
    font-size: 19px;
  }
}

@media (prefers-reduced-motion: reduce) {
  .hero,
  .kpi-grid,
  .grid-charts,
  .grid-ops,
  .grid-bottom {
    animation: none;
  }

  .kpi,
  .host-row,
  .meter__bar,
  .module-row__bar,
  .score-ring__bar,
  .kpi__bar-seg,
  .bar-row__bar,
  .verdict-bar__seg {
    transition: none;
  }
}
</style>
