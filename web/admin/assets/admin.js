const sectionMeta = {
  overview: { title: "概览" },
  "import-center": { title: "导入中心" },
  subscriptions: { title: "订阅管理" },
  nodes: { title: "节点管理" },
  "node-groups": { title: "分组管理" },
  "mihomo-nodes": { title: "mihomo节点" },
  "node-usage": { title: "节点用量" },
  "proxy-sessions": { title: "会话日志" },
  settings: { title: "配置中心" },
  "api-docs": { title: "API 文档" },
};

const MANUAL_SUBSCRIPTION_ID = "sub_manual_default";
const nodePaging = {
  page: 1,
  pageSize: 20,
  total: 0,
};
const mihomoPaging = {
  page: 1,
  pageSize: 20,
  total: 0,
};
const usagePaging = {
  page: 1,
  pageSize: 20,
  total: 0,
};
const sessionPaging = {
  page: 1,
  pageSize: 20,
  total: 0,
};
const authState = {
  enabled: false,
  authenticated: false,
};
const nodeGroupState = {
  items: [],
  expandedId: null,
  detail: null,
  detailCache: new Map(),
  nodeOptions: [],
  nodeFilter: "",
  nodeSubscriptionFilter: "",
  nodeSelectionFilter: "all",
  draftNodeIds: new Set(),
  editingId: null,
  dialogMode: "create",
  draftGroup: {
    name: "",
    port: "",
    enabled: "true",
    strategy: "random",
  },
};
const rangeFilterState = {
  usage: { startAt: "", endAt: "" },
  sessions: { startAt: "", endAt: "" },
};

const sampleNodes = [
  { name: "SG-1", type: "ss", server: "1.2.3.4", port: 443 },
  { name: "US-1", type: "trojan", server: "5.6.7.8", port: 443 },
  { name: "JP-Relay-03", type: "vmess", server: "jp.example.net", port: 8443, protocol: "vmess" },
];

const singleNodeAdvancedExamples = {
  ss: {
    password: "replace-with-password",
    cipher: "aes-128-gcm",
    udp: true,
  },
  trojan: {
    password: "replace-with-password",
    sni: "example.com",
    "skip-cert-verify": true,
    udp: true,
  },
  vmess: {
    uuid: "replace-with-uuid",
    alterId: 0,
    cipher: "auto",
    tls: true,
    network: "ws",
    "ws-opts": {
      path: "/ws",
      headers: {
        Host: "example.com",
      },
    },
  },
  vless: {
    uuid: "replace-with-uuid",
    tls: true,
    servername: "example.com",
    network: "ws",
    "ws-opts": {
      path: "/ws",
      headers: {
        Host: "example.com",
      },
    },
  },
};

function detectImportFormatHint(raw) {
  const text = String(raw || "").trim();
  if (!text) {
    return "等待输入";
  }
  if (text.startsWith("[") || (text.startsWith("{") && text.includes('"nodes"'))) {
    return "JSON 节点数组";
  }
  if (/^proxies\s*:/m.test(text)) {
    return "Clash YAML";
  }
  if (/^(ss|trojan|vless|vmess):\/\//m.test(text)) {
    return "URI 节点列表";
  }
  if (/^[A-Za-z0-9+/=\r\n\s_-]+$/.test(text) && text.replace(/[\r\n\s]/g, "").length > 32) {
    return "Base64 订阅内容";
  }
  return "待识别";
}

function el(id) {
  return document.getElementById(id);
}

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function formatDateTime(value) {
  if (!value) {
    return "-";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return new Intl.DateTimeFormat("zh-CN", {
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(date);
}

function formatBytes(value) {
  const bytes = Number(value || 0);
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return "0 B";
  }
  const units = ["B", "KB", "MB", "GB", "TB"];
  let size = bytes;
  let unitIndex = 0;
  while (size >= 1024 && unitIndex < units.length - 1) {
    size /= 1024;
    unitIndex += 1;
  }
  const fractionDigits = size >= 100 || unitIndex === 0 ? 0 : size >= 10 ? 1 : 2;
  return `${size.toFixed(fractionDigits)} ${units[unitIndex]}`;
}

function formatRate(successCount, requestCount) {
  const total = Number(requestCount || 0);
  if (!Number.isFinite(total) || total <= 0) {
    return "-";
  }
  const success = Number(successCount || 0);
  const rate = (success / total) * 100;
  return `${rate.toFixed(rate >= 100 ? 0 : 1)}%`;
}

function nodeGroupStrategyMeta(strategy) {
  switch (String(strategy || "").trim()) {
    case "sticky":
      return {
        label: "粘滞",
        code: "sticky",
        desc: "同一分组入口优先粘滞到同一节点",
      };
    case "failover":
      return {
        label: "主备",
        code: "failover",
        desc: "按顺序优先命中第一个在线节点",
      };
    case "round_robin":
      return {
        label: "轮询",
        code: "round_robin",
        desc: "按组内顺序轮询命中节点",
      };
    default:
      return {
        label: "随机",
        code: "random",
        desc: "按组内有效节点随机分发",
      };
  }
}

function toISOStringSafe(value) {
  if (!(value instanceof Date) || Number.isNaN(value.getTime())) {
    return "";
  }
  return value.toISOString();
}

function setRangeFilterState(key, selectedDates = []) {
  const [startDate, endDate] = selectedDates;
  rangeFilterState[key] = {
    startAt: toISOStringSafe(startDate),
    endAt: toISOStringSafe(endDate),
  };
}

function getRangeFilterState(key) {
  return rangeFilterState[key] || { startAt: "", endAt: "" };
}

function clearRangeFilterInput(id, key) {
  const input = el(id);
  if (!input) {
    return;
  }
  if (input._flatpickr) {
    input._flatpickr.clear();
  } else {
    input.value = "";
  }
  rangeFilterState[key] = { startAt: "", endAt: "" };
}

function initRangePicker(id, key, onChange) {
  const input = el(id);
  if (!input) {
    return;
  }
  if (!window.flatpickr) {
    return;
  }

  const locale = window.flatpickr.l10ns.zh
    ? { ...window.flatpickr.l10ns.zh, rangeSeparator: " 至 " }
    : { rangeSeparator: " 至 " };

  window.flatpickr(input, {
    mode: "range",
    enableTime: true,
    time_24hr: true,
    minuteIncrement: 1,
    dateFormat: "Y-m-d\\TH:i:S",
    altInput: true,
    altFormat: "Y-m-d H:i",
    locale,
    onChange(selectedDates) {
      setRangeFilterState(key, selectedDates);
      onChange();
    },
    onReady(_, __, instance) {
      const target = instance.altInput || input;
      target.placeholder = "选择开始时间和结束时间";
      target.readOnly = true;
    },
  });
}

function renderTablePagination(state, prefix, total, page, pageSize) {
  state.total = total;
  state.page = page;
  state.pageSize = pageSize;

  const totalPages = Math.max(1, Math.ceil((total || 0) / pageSize));
  const start = total === 0 ? 0 : (page - 1) * pageSize + 1;
  const end = total === 0 ? 0 : Math.min(total, page * pageSize);

  el(`${prefix}-pagination-meta`).textContent = total === 0 ? "共 0 条" : `第 ${start}-${end} 条，共 ${total} 条`;
  el(`${prefix}-pagination-current`).textContent = `第 ${page} / ${totalPages} 页`;
  el(`${prefix}-page-prev`).disabled = page <= 1;
  el(`${prefix}-page-next`).disabled = page >= totalPages;
}

function formatDate(value) {
  if (!value) {
    return "-";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return new Intl.DateTimeFormat("zh-CN", {
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
  }).format(date);
}

function formatShortTime(value) {
  if (!value) {
    return "-";
  }
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) {
    return value;
  }
  return new Intl.DateTimeFormat("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  }).format(date);
}

function formatGeoLabel(item) {
  const parts = [item.countryName, item.regionName, item.city]
    .map((value) => String(value || "").trim())
    .filter(Boolean);
  return parts.length ? parts.join(" / ") : "-";
}

function formatGeoCompact(item) {
  const country = String(item.countryName || "").trim();
  const region = String(item.regionName || "").trim();
  const city = String(item.city || "").trim();
  const parts = [];
  if (country) {
    parts.push(country);
  }
  if (city && city !== country) {
    parts.push(city);
  } else if (!city && region && region !== country) {
    parts.push(region);
  }
  return parts.length ? parts.join(" / ") : "-";
}

function renderActivityFeed(items = []) {
  const feed = el("activity-feed");
  if (!feed) {
    return;
  }
  if (!items.length) {
    feed.innerHTML = `
      <div class="timeline-empty">
        <div class="timeline-empty-title">暂无最近事件</div>
        <div class="timeline-empty-text">完成导入、启停或删除后，会在这里显示最近操作。</div>
      </div>
    `;
    return;
  }

  feed.innerHTML = items
    .map((item) => {
      const detail = item.detail ? `<div class="timeline-detail">${escapeHtml(item.detail)}</div>` : "";
      return `
        <div class="timeline-item">
          <span class="timeline-dot ${escapeHtml(item.tone || "muted")}"></span>
          <div class="timeline-body">
            <div class="timeline-head">
              <div class="timeline-title">${escapeHtml(item.title)}</div>
              <div class="timeline-time">${formatShortTime(item.createdAt)}</div>
            </div>
            ${detail}
          </div>
        </div>
      `;
    })
    .join("");
}

async function loadActivities() {
  const data = await apiFetch("/api/v1/admin/activities?limit=8");
  renderActivityFeed(data.items || []);
}

function setButtonBusy(button, busy, pendingText = "处理中") {
  if (!button) {
    return;
  }
  if (busy) {
    if (!button.dataset.originalHtml) {
      button.dataset.originalHtml = button.innerHTML;
    }
    button.disabled = true;
    button.classList.add("is-busy");
    button.innerHTML = `<span class="spinner-border spinner-border-sm" aria-hidden="true"></span><span>${escapeHtml(pendingText)}</span>`;
    return;
  }

  button.disabled = false;
  button.classList.remove("is-busy");
  if (button.dataset.originalHtml) {
    button.innerHTML = button.dataset.originalHtml;
  }
}

async function withBusyButton(button, pendingText, task) {
  setButtonBusy(button, true, pendingText);
  try {
    return await task();
  } finally {
    setButtonBusy(button, false);
  }
}

function showNotice(message, tone = "success") {
  const notice = el("global-notice");
  if (!notice) {
    return;
  }
  notice.className = `alert alert-important app-notice alert-${tone}`;
  notice.textContent = message;
  clearTimeout(showNotice.timer);
  showNotice.timer = setTimeout(() => {
    notice.className = "alert alert-important alert-info app-notice d-none";
    notice.textContent = "";
  }, 3500);
}

function noticeMessage(message, warning) {
  return warning ? `${message}；${warning}` : message;
}

function noticeTone(warning) {
  return warning ? "warning" : "success";
}

function buildSingleNodeAdvancedExample(type) {
  return JSON.stringify(singleNodeAdvancedExamples[type] || {}, null, 2);
}

function syncSingleNodeAdvancedPlaceholder() {
  const type = el("single-node-type")?.value || "ss";
  const field = el("single-node-advanced");
  if (!field) {
    return;
  }
  field.placeholder = `可选。填写 ${type} 的额外 Mihomo proxy 字段，例如：${buildSingleNodeAdvancedExample(type).replace(/\n/g, " ")}`;
}

function parseSingleNodeAdvancedConfig() {
  const raw = el("single-node-advanced").value.trim();
  if (!raw) {
    return {};
  }
  let parsed;
  try {
    parsed = JSON.parse(raw);
  } catch (error) {
    throw new Error("高级 Mihomo JSON 不是合法的 JSON");
  }
  if (!parsed || Array.isArray(parsed) || typeof parsed !== "object") {
    throw new Error("高级 Mihomo JSON 必须是一个对象");
  }
  return parsed;
}

async function apiFetch(url, options = {}) {
  const config = {
    headers: {},
    ...options,
  };
  if (config.body && !config.headers["Content-Type"]) {
    config.headers["Content-Type"] = "application/json";
  }

  const response = await fetch(url, config);
  const contentType = response.headers.get("content-type") || "";
  const data = contentType.includes("application/json") ? await response.json() : null;
  if (response.status === 401) {
    showAuthScreen();
    throw new Error(data?.error || "请先登录后台");
  }
  if (!response.ok) {
    throw new Error(data?.error || `request failed: ${response.status}`);
  }
  return data;
}

function showAuthScreen() {
  authState.authenticated = false;
  const screen = el("admin-auth-screen");
  const logoutBtn = el("admin-auth-logout");
  if (screen) {
    screen.classList.remove("d-none");
  }
  if (logoutBtn) {
    logoutBtn.classList.add("d-none");
  }
}

function hideAuthScreen() {
  authState.authenticated = true;
  const screen = el("admin-auth-screen");
  const logoutBtn = el("admin-auth-logout");
  if (screen) {
    screen.classList.add("d-none");
  }
  if (logoutBtn && authState.enabled) {
    logoutBtn.classList.remove("d-none");
  }
}

async function fetchAuthStatus() {
  const response = await fetch("/api/v1/admin/auth/status");
  const data = await response.json();
  authState.enabled = Boolean(data.enabled);
  authState.authenticated = Boolean(data.authenticated);
  if (!authState.enabled || authState.authenticated) {
    hideAuthScreen();
  } else {
    showAuthScreen();
  }
  return data;
}

async function loginAdmin() {
  const key = el("admin-auth-key").value.trim();
  if (!key) {
    throw new Error("请输入管理员口令");
  }
  const data = await apiFetch("/api/v1/admin/auth/login", {
    method: "POST",
    body: JSON.stringify({ key }),
  });
  authState.enabled = Boolean(data.enabled);
  authState.authenticated = Boolean(data.authenticated);
  hideAuthScreen();
}

async function logoutAdmin() {
  await apiFetch("/api/v1/admin/auth/logout", {
    method: "POST",
  });
  showAuthScreen();
}

function debounce(fn, delay = 240) {
  let timer = null;
  return (...args) => {
    window.clearTimeout(timer);
    timer = window.setTimeout(() => fn(...args), delay);
  };
}

async function copyText(text, successMessage = "已复制") {
  const value = String(text || "").trim();
  if (!value) {
    showNotice("没有可复制的内容", "warning");
    return;
  }
  if (navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(value);
    showNotice(successMessage, "success");
    return;
  }
  const temp = document.createElement("textarea");
  temp.value = value;
  temp.setAttribute("readonly", "readonly");
  temp.style.position = "fixed";
  temp.style.left = "-9999px";
  document.body.appendChild(temp);
  temp.select();
  document.execCommand("copy");
  document.body.removeChild(temp);
  showNotice(successMessage, "success");
}

function setActiveSection(sectionId) {
  const sections = document.querySelectorAll("[data-section]");
  const navLinks = document.querySelectorAll("[data-section-target]");
  const title = el("page-title");
  const resolvedId = sectionMeta[sectionId] ? sectionId : "overview";

  sections.forEach((section) => {
    section.classList.toggle("active", section.dataset.section === resolvedId);
  });

  navLinks.forEach((link) => {
    link.classList.toggle("active", link.dataset.sectionTarget === resolvedId);
  });

  if (title) {
    title.textContent = sectionMeta[resolvedId].title;
  }
  if (window.location.hash !== `#${resolvedId}`) {
    window.history.replaceState(null, "", `#${resolvedId}`);
  }
}

function bindSectionSwitching() {
  document.querySelectorAll("[data-section-target]").forEach((node) => {
    node.addEventListener("click", (event) => {
      const sectionId = node.dataset.sectionTarget;
      if (!sectionId) {
        return;
      }
      event.preventDefault();
      setActiveSection(sectionId);
    });
  });
}

function setActiveApiDocTab(tabId) {
  const tabs = document.querySelectorAll("[data-api-tab-target]");
  const panels = document.querySelectorAll("[data-api-tab-panel]");
  const resolvedId = Array.from(tabs).some((tab) => tab.dataset.apiTabTarget === tabId) ? tabId : "public";

  tabs.forEach((tab) => {
    const active = tab.dataset.apiTabTarget === resolvedId;
    tab.classList.toggle("active", active);
    tab.setAttribute("aria-selected", active ? "true" : "false");
  });

  panels.forEach((panel) => {
    const active = panel.dataset.apiTabPanel === resolvedId;
    panel.classList.toggle("active", active);
    panel.hidden = !active;
  });

  try {
    window.localStorage.setItem("admin-api-doc-tab", resolvedId);
  } catch (error) {
    // 忽略隐身模式等场景下的存储异常
  }
}

function bindApiDocTabs() {
  const tabs = document.querySelectorAll("[data-api-tab-target]");
  if (!tabs.length) {
    return;
  }

  tabs.forEach((tab) => {
    tab.addEventListener("click", () => {
      setActiveApiDocTab(tab.dataset.apiTabTarget || "public");
    });
  });

  let initialTab = "public";
  try {
    initialTab = window.localStorage.getItem("admin-api-doc-tab") || initialTab;
  } catch (error) {
    initialTab = "public";
  }
  setActiveApiDocTab(initialTab);
}

function enhanceApiDocCopyButtons() {
  document.querySelectorAll(".api-doc-block").forEach((block) => {
    if (block.querySelector(".api-doc-copy-btn")) {
      return;
    }
    const title = block.querySelector(".api-doc-title");
    const code = block.querySelector(".api-doc-code");
    if (!title || !code) {
      return;
    }
    const button = document.createElement("button");
    button.type = "button";
    button.className = "btn btn-sm api-doc-copy-btn";
    button.textContent = "复制";
    button.addEventListener("click", async () => {
      try {
        await copyText(code.textContent, "示例已复制");
      } catch (error) {
        showNotice(error.message || "复制失败", "danger");
      }
    });
    title.appendChild(button);
  });
}

function bindJsonActions() {
  const jsonField = el("nodes-json");
  const fillBtn = el("fill-sample-json");
  const clearBtn = el("clear-json");
  const formatPill = el("batch-import-format");
  if (!jsonField || !fillBtn || !clearBtn || !formatPill) {
    return;
  }

  const syncHint = () => {
    const hint = detectImportFormatHint(jsonField.value);
    formatPill.textContent = hint;
    formatPill.classList.toggle("muted", hint === "等待输入" || hint === "待识别");
  };

  fillBtn.addEventListener("click", () => {
    jsonField.value = JSON.stringify(sampleNodes, null, 2);
    syncHint();
  });

  clearBtn.addEventListener("click", () => {
    jsonField.value = "";
    clearBatchPreview();
    syncHint();
    jsonField.focus();
  });

  jsonField.addEventListener("input", () => {
    clearBatchPreview(true);
    syncHint();
  });

  syncHint();
}

function bindSingleNodeAdvancedEditor() {
  const typeField = el("single-node-type");
  const advancedField = el("single-node-advanced");
  const fillBtn = el("single-node-fill-example");
  const clearBtn = el("single-node-clear-advanced");
  if (!typeField || !advancedField || !fillBtn || !clearBtn) {
    return;
  }

  const fillExample = () => {
    advancedField.value = buildSingleNodeAdvancedExample(typeField.value);
  };

  typeField.addEventListener("change", () => {
    syncSingleNodeAdvancedPlaceholder();
  });
  fillBtn.addEventListener("click", () => {
    fillExample();
    advancedField.focus();
  });
  clearBtn.addEventListener("click", () => {
    advancedField.value = "";
    advancedField.focus();
  });

  syncSingleNodeAdvancedPlaceholder();
}

function clearBatchPreview(keepSummary = false) {
  const shell = el("batch-preview-shell");
  const summary = el("batch-preview-summary");
  const format = el("batch-preview-format");
  const stats = el("batch-preview-stats");
  const list = el("batch-preview-list");
  const issuesShell = el("batch-preview-issues-shell");
  const issues = el("batch-preview-issues");
  if (!shell || !summary || !format || !stats || !list || !issuesShell || !issues) {
    return;
  }
  shell.classList.add("d-none");
  format.textContent = "-";
  stats.innerHTML = "";
  if (!keepSummary) {
    summary.textContent = "尚未执行预解析";
  }
  list.innerHTML = "";
  issuesShell.classList.add("d-none");
  issues.innerHTML = "";
}

function renderBatchPreview(preview) {
  const shell = el("batch-preview-shell");
  const summary = el("batch-preview-summary");
  const format = el("batch-preview-format");
  const stats = el("batch-preview-stats");
  const list = el("batch-preview-list");
  const issuesShell = el("batch-preview-issues-shell");
  const issues = el("batch-preview-issues");
  if (!shell || !summary || !format || !stats || !list || !issuesShell || !issues) {
    return;
  }
  const items = preview.items || [];
  const invalidItems = preview.issues || [];
  shell.classList.remove("d-none");
  summary.textContent = `共识别 ${preview.count || 0} 条，当前预览前 ${items.length} 条有效节点`;
  format.textContent = preview.format || "已识别";
  stats.innerHTML = `
    <span class="batch-preview-stat good">有效 ${preview.validCount || 0}</span>
    <span class="batch-preview-stat ${invalidItems.length ? "bad" : "neutral"}">无效 ${preview.invalidCount || 0}</span>
  `;
  list.innerHTML = items.length
    ? items
        .map(
          (item) => `
            <div class="batch-preview-item">
              <div class="batch-preview-name">${escapeHtml(item.name || "-")}</div>
              <div class="batch-preview-meta">${escapeHtml(item.type || item.protocol || "-")} · ${escapeHtml(item.server || "-")} · ${escapeHtml(item.port || "-")}</div>
            </div>
          `,
        )
        .join("")
    : '<div class="batch-preview-empty">没有识别到可导入节点</div>';
  if (invalidItems.length) {
    issuesShell.classList.remove("d-none");
    issues.innerHTML = invalidItems
      .map(
        (item) => `
          <div class="batch-preview-issue">
            <div class="batch-preview-issue-input">${escapeHtml(item.input || "-")}</div>
            <div class="batch-preview-issue-reason">${escapeHtml(item.reason || "解析失败")}</div>
          </div>
        `,
      )
      .join("");
  } else {
    issuesShell.classList.add("d-none");
    issues.innerHTML = "";
  }
}

function bindFormGuards() {
  document.querySelectorAll("form").forEach((form) => {
    form.addEventListener("submit", (event) => {
      event.preventDefault();
    });
  });
}

async function loadSummary() {
  const data = await apiFetch("/api/v1/admin/dashboard/summary");
  el("summary-subscription-total").textContent = String(data.subscriptionTotal ?? 0);
  el("summary-subscription-enabled").textContent = `已启用 ${data.subscriptionEnabled ?? 0}`;
  el("summary-node-total").textContent = String(data.nodeTotal ?? 0);
  el("summary-node-enabled").textContent = String(data.nodeEnabled ?? 0);
  el("subscriptions-summary-enabled").textContent = String(data.subscriptionEnabled ?? 0);
  el("nodes-summary-total").textContent = String(data.nodeTotal ?? 0);
  el("nodes-summary-alive").textContent = String(data.nodeAlive ?? 0);
  el("nodes-summary-offline").textContent = String(Math.max((data.nodeTotal ?? 0) - (data.nodeAlive ?? 0), 0));

  const rate = data.nodeTotal > 0 ? Math.round(((data.nodeAlive ?? 0) / data.nodeTotal) * 100) : 0;
  el("summary-node-enabled-rate").textContent = `${rate}%`;

  if (data.lastImportAt) {
    el("summary-last-import-time").textContent = formatShortTime(data.lastImportAt);
    el("summary-last-import-date").textContent = new Intl.DateTimeFormat("zh-CN", {
      month: "2-digit",
      day: "2-digit",
    }).format(new Date(data.lastImportAt));
    el("summary-last-import-note").textContent = "最近一次同步已完成";
    el("subscriptions-summary-last-import").textContent = formatShortTime(data.lastImportAt);
  } else {
    el("summary-last-import-time").textContent = "-";
    el("summary-last-import-date").textContent = "未导入";
    el("summary-last-import-note").textContent = "等待下一次导入";
    el("subscriptions-summary-last-import").textContent = "未导入";
  }
}

function renderNodeCheckStatus(status = {}) {
  el("node-check-status-running").textContent = status.running ? "执行中" : "空闲";
  el("node-check-status-started").textContent = formatDateTime(status.lastStartedAt);
  el("node-check-status-finished").textContent = formatDateTime(status.lastFinishedAt);
  el("node-check-status-next-run").textContent = status.nextScheduledAt ? formatDateTime(status.nextScheduledAt) : "未计划";
  el("node-check-status-checked").textContent = String(status.lastChecked ?? 0);
  el("node-check-status-alive").textContent = String(status.lastAlive ?? 0);
  el("node-check-status-failed").textContent = String(status.lastFailed ?? 0);
  el("node-check-status-error").textContent = status.lastError ? `最近错误：${status.lastError}` : "最近没有错误";
}

function renderNodeCheckSettings(data) {
  if (!data) {
    return;
  }
  el("node-check-enabled").value = String(Boolean(data.enabled));
  el("node-check-target-url").value = data.targetUrl || "";
  el("node-check-timeout-sec").value = String(data.timeoutSec ?? 15);
  el("node-check-interval-min").value = String(data.intervalMin ?? 10);
  el("node-check-batch-size").value = String(data.batchSize ?? 20);
  el("node-check-enabled-only").value = String(Boolean(data.enabledOnly));
  el("node-check-skip-disabled-subscription").value = String(Boolean(data.skipDisabledSubscription));
  el("settings-check-enabled").textContent = data.enabled ? "启用" : "关闭";
  renderNodeCheckStatus(data.status || {});
  renderLogCleanupSettings(data.logCleanup || null);
}

async function loadNodeCheckSettings() {
  const data = await apiFetch("/api/v1/admin/settings/node-check");
  renderNodeCheckSettings(data);
}

function renderLogCleanupStatus(status = {}) {
  el("log-cleanup-status-running").textContent = status.running ? "执行中" : "空闲";
  el("log-cleanup-status-started").textContent = formatDateTime(status.lastStartedAt);
  el("log-cleanup-status-finished").textContent = formatDateTime(status.lastFinishedAt);
  el("log-cleanup-status-next-run").textContent = status.nextScheduledAt ? formatDateTime(status.nextScheduledAt) : "未计划";
  el("log-cleanup-status-deleted").textContent = String(status.lastDeleted ?? 0);
  el("log-cleanup-status-error").textContent = status.lastError ? `最近错误：${status.lastError}` : "最近没有错误";
}

function renderLogCleanupSettings(data) {
  if (!data) {
    return;
  }
  el("log-cleanup-enabled").value = String(Boolean(data.enabled));
  el("log-cleanup-retention-days").value = String(data.retentionDays ?? 2);
  el("settings-log-cleanup-enabled").textContent = data.enabled ? `启用 · ${data.retentionDays} 天` : "关闭";
  renderLogCleanupStatus(data.status || {});
}

async function loadLogCleanupSettings() {
  const data = await apiFetch("/api/v1/admin/settings/log-cleanup");
  renderLogCleanupSettings(data);
}

async function saveNodeCheckSettings() {
  const payload = {
    enabled: el("node-check-enabled").value === "true",
    targetUrl: el("node-check-target-url").value.trim(),
    timeoutSec: Number(el("node-check-timeout-sec").value || 0),
    intervalMin: Number(el("node-check-interval-min").value || 0),
    batchSize: Number(el("node-check-batch-size").value || 0),
    enabledOnly: el("node-check-enabled-only").value === "true",
    skipDisabledSubscription: el("node-check-skip-disabled-subscription").value === "true",
  };
  const data = await apiFetch("/api/v1/admin/settings/node-check", {
    method: "PUT",
    body: JSON.stringify(payload),
  });
  renderNodeCheckSettings(data);
}

async function saveLogCleanupSettings() {
  const payload = {
    enabled: el("log-cleanup-enabled").value === "true",
    retentionDays: Number(el("log-cleanup-retention-days").value || 0),
  };
  const data = await apiFetch("/api/v1/admin/settings/log-cleanup", {
    method: "PUT",
    body: JSON.stringify(payload),
  });
  renderLogCleanupSettings(data);
}

async function runNodeCheckNow() {
  const data = await apiFetch("/api/v1/admin/settings/node-check/run", {
    method: "POST",
  });
  renderNodeCheckStatus(data);
  await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeCheckSettings(), loadNodeUsage(), loadProxySessions(), refreshNodeGroupData()]);
}

function renderSubscriptions(items) {
  const tbody = el("subscriptions-table-body");
  if (!tbody) {
    return;
  }
  if (!items.length) {
    tbody.innerHTML = `<tr><td colspan="8" class="text-secondary">暂无订阅数据</td></tr>`;
    return;
  }

  tbody.innerHTML = items
    .map((item) => {
      const enabled = Boolean(item.enabled);
      const isManual = item.id === MANUAL_SUBSCRIPTION_ID;
      const nodeCount = Number(item.nodeCount || 0);
      const rangeLabel = isManual
        ? "手动导入"
        : item.portStart > 0 && item.portEnd > 0
          ? `${item.portStart} - ${item.portEnd}`
          : "自动分配";
      const actions = [];
      if (!isManual) {
        actions.push(`
          <button type="button" class="btn btn-sm action-chip action-chip-primary" data-action="subscription-import" data-id="${item.id}" data-name="${escapeHtml(item.name)}">导入</button>
        `);
      }
      if (nodeCount > 0) {
        actions.push(`
          <button type="button" class="btn btn-sm action-chip action-chip-danger" data-action="subscription-delete-nodes" data-id="${item.id}" data-name="${escapeHtml(item.name)}">删除节点</button>
        `);
      }
      if (!isManual) {
        actions.push(`
          <button type="button" class="btn btn-sm action-chip ${enabled ? "action-chip-neutral" : "action-chip-success"}" data-action="subscription-toggle" data-id="${item.id}" data-name="${escapeHtml(item.name)}" data-enabled="${enabled}">
            ${enabled ? "停用" : "启用"}
          </button>
        `);
        actions.push(`
          <button type="button" class="btn btn-sm action-chip action-chip-danger" data-action="subscription-delete" data-id="${item.id}" data-name="${escapeHtml(item.name)}">删除</button>
        `);
      }
      return `
        <tr>
          <td><div class="table-primary-cell">${escapeHtml(item.name)}</div></td>
          <td>
            <div class="subscription-url-wrap">
              <div class="subscription-url-cell text-secondary" title="${escapeHtml(item.url)}">${escapeHtml(item.url)}</div>
              <button type="button" class="btn btn-sm url-copy-btn" data-action="subscription-copy-url" data-url="${escapeHtml(item.url)}">复制</button>
            </div>
          </td>
          <td class="table-col-center"><span class="count-chip">${nodeCount}</span></td>
          <td class="table-col-center"><span class="range-chip">${escapeHtml(rangeLabel)}</span></td>
          <td class="table-col-center"><span class="badge ${enabled ? "badge-soft-success" : "badge-soft-warning"}">${enabled ? "启用" : "停用"}</span></td>
          <td class="table-col-center">${formatDateTime(item.lastImportedAt)}</td>
          <td class="table-col-center">${formatDate(item.createdAt)}</td>
          <td class="table-col-center">
            <div class="table-action-group">${actions.join("")}</div>
          </td>
        </tr>
      `;
    })
    .join("");
}

async function loadSubscriptions() {
  const params = new URLSearchParams();
  const keyword = el("subscriptions-keyword").value.trim();
  const enabled = el("subscriptions-enabled").value;
  if (keyword) {
    params.set("keyword", keyword);
  }
  if (enabled !== "") {
    params.set("enabled", enabled);
  }
  const suffix = params.toString() ? `?${params.toString()}` : "";
  const data = await apiFetch(`/api/v1/admin/subscriptions${suffix}`);
  renderSubscriptions(data.items || []);
}

function renderNodeSubscriptionOptions(items) {
  const options = [`<option value="">全部订阅</option>`]
    .concat(
      (items || []).map(
        (item) => `<option value="${escapeHtml(item.id)}">${escapeHtml(item.name)}</option>`,
      ),
    )
    .join("");
  ["nodes-subscription", "usage-subscription"].forEach((id) => {
    const select = el(id);
    if (!select) {
      return;
    }
    const current = select.value;
    select.innerHTML = options;
    if ([...select.options].some((option) => option.value === current)) {
      select.value = current;
    }
  });
}

async function loadNodeSubscriptionOptions() {
  const data = await apiFetch("/api/v1/admin/subscriptions");
  renderNodeSubscriptionOptions(data.items || []);
}

function renderNodes(items) {
  const tbody = el("nodes-table-body");
  if (!tbody) {
    return;
  }
  if (!items.length) {
    tbody.innerHTML = `<tr><td colspan="10" class="text-secondary">暂无节点数据</td></tr>`;
    return;
  }

  tbody.innerHTML = items
    .map((item) => {
      const enabled = Boolean(item.enabled);
      const lockedBySubscription = Boolean(item.sourceSubscriptionId) && item.sourceSubscriptionEnabled === false;
      const alive = item.alive === true ? "在线" : item.alive === false ? "离线" : "未知";
      const aliveClass = item.alive === true ? "badge-soft-success" : item.alive === false ? "badge-soft-danger" : "badge-soft-muted";
      const actionDisabledAttr = lockedBySubscription ? "disabled" : "";
      const actionDisabledClass = lockedBySubscription ? "action-chip-disabled" : "";
      const subscriptionText = lockedBySubscription
        ? `${escapeHtml(item.sourceSubscriptionName || "所属订阅")} · 已停用`
        : escapeHtml(item.sourceSubscriptionName || "手动导入");
      const geoLabel = formatGeoLabel(item);
      const geoCompact = formatGeoCompact(item);
      const nodeTitleParts = [item.name, item.server].map((value) => String(value || "").trim()).filter(Boolean);
      return `
        <tr>
          <td class="node-name-col"><div class="table-primary-cell node-name-cell node-name-cell-compact" title="${escapeHtml(nodeTitleParts.join("\n"))}">${escapeHtml(item.name)}</div></td>
          <td class="table-col-center"><code>${item.port}</code></td>
          <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.protocol || "-")}</span></td>
          <td class="node-subscription-col"><div class="sub-cell node-subscription-cell ${lockedBySubscription ? "sub-cell-muted" : ""}">${subscriptionText}</div></td>
          <td>
            <div class="geo-cell" title="${escapeHtml(geoLabel)}">${escapeHtml(geoCompact)}</div>
          </td>
          <td class="table-col-center"><span class="badge ${enabled ? "badge-soft-success" : "badge-soft-warning"}">${enabled ? "启用" : "停用"}</span></td>
          <td class="table-col-center"><span class="badge ${aliveClass}">${alive}</span></td>
          <td class="table-col-center"><span class="latency-chip ${item.latencyMs ? "" : "latency-chip-empty"}">${item.latencyMs ? `${item.latencyMs} ms` : "-"}</span></td>
          <td class="table-col-center"><div class="sub-cell">${formatDateTime(item.lastCheckedAt)}</div></td>
          <td class="table-col-center">
            <div class="table-action-group">
              <button type="button" class="btn btn-sm action-chip action-chip-primary ${actionDisabledClass}" data-action="node-check" data-id="${item.id}" data-name="${escapeHtml(item.name)}" ${actionDisabledAttr}>
                检测
              </button>
              <button type="button" class="btn btn-sm action-chip ${enabled ? "action-chip-neutral" : "action-chip-success"} ${actionDisabledClass}" data-action="node-toggle" data-id="${item.id}" data-name="${escapeHtml(item.name)}" data-enabled="${enabled}" ${actionDisabledAttr}>
                ${enabled ? "停用" : "启用"}
              </button>
              <button type="button" class="btn btn-sm action-chip action-chip-danger ${actionDisabledClass}" data-action="node-delete" data-id="${item.id}" data-name="${escapeHtml(item.name)}" ${actionDisabledAttr}>删除</button>
            </div>
          </td>
        </tr>
      `;
    })
    .join("");
}

function renderNodePagination(total, page, pageSize) {
  renderTablePagination(nodePaging, "nodes", total, page, pageSize);
}

async function loadNodes() {
  const params = new URLSearchParams();
  const keyword = el("nodes-keyword").value.trim();
  const location = el("nodes-location").value.trim();
  const protocol = el("nodes-protocol").value;
  const subscriptionId = el("nodes-subscription").value;
  const alive = el("nodes-alive").value;
  if (keyword) {
    params.set("keyword", keyword);
  }
  if (location) {
    params.set("location", location);
  }
  if (protocol) {
    params.set("protocol", protocol);
  }
  if (subscriptionId) {
    params.set("subscriptionId", subscriptionId);
  }
  if (alive !== "") {
    params.set("alive", alive);
  }
  params.set("page", String(nodePaging.page));
  params.set("pageSize", String(nodePaging.pageSize));
  const suffix = params.toString() ? `?${params.toString()}` : "";
  const data = await apiFetch(`/api/v1/admin/nodes${suffix}`);
  const rawItems = data.items || [];
  const hasServerPaging = Number.isFinite(Number(data.page)) && Number.isFinite(Number(data.pageSize));
  const total = Number(data.total || rawItems.length || 0);
  const pageSize = hasServerPaging ? Number(data.pageSize) : nodePaging.pageSize;
  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  if (total > 0 && nodePaging.page > totalPages) {
    nodePaging.page = totalPages;
    return loadNodes();
  }

  const items = hasServerPaging
    ? rawItems
    : rawItems.slice((nodePaging.page - 1) * nodePaging.pageSize, nodePaging.page * nodePaging.pageSize);
  const page = hasServerPaging ? Number(data.page) : nodePaging.page;

  renderNodes(items);
  renderNodePagination(total, page, pageSize);
}

function renderNodeGroupSummary(items) {
  el("node-groups-summary-total").textContent = String(items.length);
  el("node-groups-summary-enabled").textContent = String(items.filter((item) => item.enabled).length);
  const attachedNodes = items.reduce((sum, item) => sum + Number(item.nodeCount || 0), 0);
  el("node-groups-summary-nodes").textContent = String(attachedNodes);
}

function renderNodeGroups(items) {
  const tbody = el("node-groups-table-body");
  if (!tbody) {
    return;
  }
  renderNodeGroupSummary(items);
  if (!items.length) {
    tbody.innerHTML = `<tr><td colspan="10" class="text-secondary">暂无分组数据</td></tr>`;
    return;
  }

  tbody.innerHTML = items
    .map((item) => {
      const expanded = Number(nodeGroupState.expandedId) === Number(item.id);
      const detail = expanded ? nodeGroupState.detailCache.get(Number(item.id)) : null;
      const strategyMeta = nodeGroupStrategyMeta(item.strategy);
      const requestCount24h = Number(item.requestCount24h || 0);
      const successCount24h = Number(item.successCount24h || 0);
      const failureCount24h = Number(item.failureCount24h || 0);
      return `
        <tr class="${expanded ? "node-group-row-expanded" : ""}">
          <td><div class="table-primary-cell">${escapeHtml(item.name)}</div></td>
          <td class="table-col-center"><span class="range-chip group-port-chip">${escapeHtml(item.port || "-")}</span></td>
          <td class="table-col-center">
            <div class="node-group-strategy-cell">
              <span class="proto-chip node-group-strategy-chip" title="${escapeHtml(`${strategyMeta.code} · ${strategyMeta.desc}`)}">${escapeHtml(strategyMeta.label)}</span>
            </div>
          </td>
          <td class="table-col-center"><span class="count-chip">${Number(item.nodeCount || 0)}</span></td>
          <td class="table-col-center"><span class="count-chip">${Number(item.enabledNodeCount || 0)}</span></td>
          <td class="table-col-center"><span class="count-chip">${Number(item.aliveNodeCount || 0)}</span></td>
          <td class="table-col-center">
            <div class="node-group-usage-cell">
              <span class="count-chip" title="${escapeHtml(`24h 请求 ${requestCount24h}，成功 ${successCount24h}，失败 ${failureCount24h}`)}">${formatRate(successCount24h, requestCount24h)}</span>
            </div>
          </td>
          <td class="table-col-center"><div class="sub-cell">${formatDateTime(item.lastUsedAt)}</div></td>
          <td class="table-col-center"><span class="badge ${item.enabled ? "badge-soft-success" : "badge-soft-warning"}">${item.enabled ? "启用" : "停用"}</span></td>
          <td class="table-col-center">
            <div class="table-action-group">
              <button type="button" class="btn btn-sm action-chip ${expanded ? "action-chip-selected" : "action-chip-primary"}" data-action="node-group-expand" data-id="${item.id}" data-name="${escapeHtml(item.name)}">
                ${expanded ? "收起节点" : "查看节点"}
              </button>
              <button type="button" class="btn btn-sm action-chip action-chip-primary" data-action="node-group-edit" data-id="${item.id}" data-name="${escapeHtml(item.name)}">编辑</button>
              <button type="button" class="btn btn-sm action-chip ${item.enabled ? "action-chip-neutral" : "action-chip-success"}" data-action="node-group-toggle" data-id="${item.id}" data-name="${escapeHtml(item.name)}" data-enabled="${item.enabled}" data-port="${item.port}" data-strategy="${escapeHtml(item.strategy || "random")}">
                ${item.enabled ? "停用" : "启用"}
              </button>
              <button type="button" class="btn btn-sm action-chip action-chip-danger" data-action="node-group-delete" data-id="${item.id}" data-name="${escapeHtml(item.name)}">删除</button>
            </div>
          </td>
        </tr>
        ${
          expanded
            ? `
              <tr class="node-group-detail-row">
                <td colspan="10">
                  ${renderNodeGroupDetailContent(detail)}
                </td>
              </tr>
            `
            : ""
        }
      `;
    })
    .join("");
}

function clearNodeGroupEditor() {
  nodeGroupState.detail = null;
  nodeGroupState.editingId = null;
  nodeGroupState.dialogMode = "create";
  nodeGroupState.nodeFilter = "";
  nodeGroupState.nodeSubscriptionFilter = "";
  nodeGroupState.nodeSelectionFilter = "all";
  nodeGroupState.draftNodeIds = new Set();
  nodeGroupState.draftGroup = createNodeGroupDraft();
  const filterInput = el("node-group-node-filter");
  if (filterInput) {
    filterInput.value = "";
  }
  const subscriptionFilterInput = el("node-group-node-subscription-filter");
  if (subscriptionFilterInput) {
    subscriptionFilterInput.value = "";
  }
  const selectionFilterInput = el("node-group-node-selection-filter");
  if (selectionFilterInput) {
    selectionFilterInput.value = "all";
  }
  renderNodeGroupEditor();
  renderNodeGroups(nodeGroupState.items);
}

function createNodeGroupDraft(group = null) {
  return {
    name: group?.name || "",
    port: group?.port ? String(group.port) : "",
    enabled: String(group?.enabled ?? true),
    strategy: group?.strategy || "random",
  };
}

function nodeMatchesGroupFilter(node, keyword) {
  if (!keyword) {
    return true;
  }
  const text = [
    node.name,
    node.server,
    node.sourceSubscriptionName,
    formatGeoLabel(node),
    node.protocol,
    node.port,
  ]
    .join(" ")
    .toLowerCase();
  return text.includes(keyword);
}

function nodeMatchesGroupSelectionFilter(node) {
  switch (String(nodeGroupState.nodeSelectionFilter || "all")) {
    case "selected":
      return nodeGroupState.draftNodeIds.has(node.id);
    case "unselected":
      return !nodeGroupState.draftNodeIds.has(node.id);
    default:
      return true;
  }
}

function nodeMatchesGroupSubscriptionFilter(node) {
  const filterValue = String(nodeGroupState.nodeSubscriptionFilter || "").trim();
  if (!filterValue) {
    return true;
  }
  const subscriptionID = String(node.sourceSubscriptionId || MANUAL_SUBSCRIPTION_ID).trim();
  return subscriptionID === filterValue;
}

function renderNodeGroupSubscriptionOptions() {
  const select = el("node-group-node-subscription-filter");
  if (!select) {
    return;
  }
  const options = [{ id: "", name: "全部订阅" }];
  const seen = new Set();
  nodeGroupState.nodeOptions.forEach((item) => {
    const id = String(item.sourceSubscriptionId || MANUAL_SUBSCRIPTION_ID).trim();
    if (!id || seen.has(id)) {
      return;
    }
    seen.add(id);
    options.push({
      id,
      name: String(item.sourceSubscriptionName || "手动导入").trim() || "手动导入",
    });
  });
  const current = nodeGroupState.nodeSubscriptionFilter || "";
  select.innerHTML = options
    .map((item) => `<option value="${escapeHtml(item.id)}">${escapeHtml(item.name)}</option>`)
    .join("");
  if ([...select.options].some((option) => option.value === current)) {
    select.value = current;
  } else {
    select.value = "";
    nodeGroupState.nodeSubscriptionFilter = "";
  }
}

function renderNodeGroupDetailContent(detail) {
  if (!detail) {
    return `<div class="node-group-detail-shell"><div class="node-group-detail-empty">节点数据加载中...</div></div>`;
  }
  const items = detail.nodes || [];
  const stats24h = detail.stats24h || {};
  const nodeStats = new Map((detail.nodeStats || []).map((item) => [String(item.nodeId), item]));
  const recentRoutes = detail.recentRoutes || [];
  if (!items.length) {
    return `
      <div class="node-group-detail-shell">
        <div class="node-group-detail-head">
          <div>
            <div class="node-group-detail-title">分组节点</div>
            <div class="node-group-detail-note">当前分组下还没有节点，点击“编辑”后可补充节点关系。</div>
          </div>
        </div>
        <div class="node-group-detail-empty">当前分组下暂无节点</div>
      </div>
    `;
  }

  return `
    <div class="node-group-detail-shell">
      <div class="node-group-detail-head">
        <div>
          <div class="node-group-detail-title">分组节点</div>
          <div class="node-group-detail-note">当前分组共 ${items.length} 个节点，下面的统计窗口为最近 24 小时。</div>
        </div>
        <div class="node-group-detail-metrics">
          <div class="node-group-detail-metric">
            <span class="count-chip">${Number(stats24h.requestCount || 0)}</span>
            <span class="sub-cell">24h 命中</span>
          </div>
          <div class="node-group-detail-metric">
            <span class="usage-stat-pair">${Number(stats24h.successCount || 0)} / ${Number(stats24h.failureCount || 0)}</span>
            <span class="sub-cell">成功 / 失败</span>
          </div>
          <div class="node-group-detail-metric">
            <span class="latency-chip ${stats24h.requestCount ? "" : "latency-chip-empty"}">${formatRate(stats24h.successCount, stats24h.requestCount)}</span>
            <span class="sub-cell">成功率</span>
          </div>
          <div class="node-group-detail-metric">
            <span class="sub-cell">${formatDateTime(stats24h.lastUsedAt)}</span>
            <span class="sub-cell">最近命中</span>
          </div>
        </div>
      </div>
      <div class="node-group-route-shell">
        <div class="node-group-route-head">
          <div class="node-group-detail-title">最近命中日志</div>
          <div class="node-group-detail-note">用于观察当前分组最近实际命中了哪个节点，以及策略与客户端标识。</div>
        </div>
        ${
          recentRoutes.length
            ? `
              <div class="table-responsive node-group-route-table-wrap">
                <table class="table table-vcenter table-hover card-table node-group-route-table">
                  <thead>
                    <tr>
                      <th class="table-col-center">时间</th>
                      <th class="table-col-center">策略</th>
                      <th>客户端</th>
                      <th>命中节点</th>
                      <th>目标</th>
                      <th class="table-col-center">协议</th>
                      <th class="table-col-center">状态</th>
                    </tr>
                  </thead>
                  <tbody>
                    ${recentRoutes
                      .map((item) => {
                        const target = item.targetHost ? `${item.targetHost}${item.targetPort ? `:${item.targetPort}` : ""}` : "-";
                        const routeNode = item.nodeName || (item.nodePort ? `端口 ${item.nodePort}` : "-");
                        return `
                          <tr>
                            <td class="table-col-center"><span class="sub-cell">${formatDateTime(item.createdAt)}</span></td>
                            <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.nodeGroupStrategy || "-")}</span></td>
                            <td><span class="sub-cell">${escapeHtml(item.clientKey || "-")}</span></td>
                            <td><div class="table-primary-cell node-name-cell" title="${escapeHtml(routeNode)}">${escapeHtml(routeNode)}</div></td>
                            <td><div class="sub-cell">${escapeHtml(target)}</div></td>
                            <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.protocol || "-")}</span></td>
                            <td class="table-col-center"><span class="badge ${sessionStatusClass(item.status)}">${escapeHtml(sessionStatusLabel(item.status))}</span></td>
                          </tr>
                        `;
                      })
                      .join("")}
                  </tbody>
                </table>
              </div>
            `
            : `<div class="node-group-detail-empty">当前分组还没有最近命中日志</div>`
        }
      </div>
      <div class="table-responsive node-group-detail-table-wrap">
        <table class="table table-vcenter table-hover card-table node-group-detail-table">
          <thead>
            <tr>
              <th>节点名称</th>
              <th class="table-col-center">本地端口</th>
              <th class="table-col-center">协议</th>
              <th>所属订阅</th>
              <th>归属地</th>
              <th class="table-col-center">状态</th>
              <th class="table-col-center">存活</th>
              <th class="table-col-center">延迟</th>
              <th class="table-col-center">24h 命中</th>
              <th class="table-col-center">成功 / 失败</th>
              <th class="table-col-center">最近命中</th>
            </tr>
          </thead>
          <tbody>
            ${items
              .map((item) => {
                const nodeStat = nodeStats.get(String(item.id)) || {};
                const lockedBySubscription = Boolean(item.sourceSubscriptionId) && item.sourceSubscriptionEnabled === false;
                const subscriptionText = lockedBySubscription
                  ? `${escapeHtml(item.sourceSubscriptionName || "所属订阅")} · 已停用`
                  : escapeHtml(item.sourceSubscriptionName || "手动导入");
                const geoLabel = formatGeoLabel(item);
                const geoCompact = formatGeoCompact(item);
                const alive = item.alive === true ? "在线" : item.alive === false ? "离线" : "未知";
                const aliveClass = item.alive === true ? "badge-soft-success" : item.alive === false ? "badge-soft-danger" : "badge-soft-muted";
                const requestCount = Number(nodeStat.requestCount || 0);
                const successCount = Number(nodeStat.successCount || 0);
                const failureCount = Number(nodeStat.failureCount || 0);
                return `
                  <tr>
                    <td><div class="table-primary-cell node-name-cell" title="${escapeHtml(item.name || "-")}">${escapeHtml(item.name || "-")}</div></td>
                    <td class="table-col-center"><code>${escapeHtml(item.port || "-")}</code></td>
                    <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.protocol || "-")}</span></td>
                    <td><div class="sub-cell ${lockedBySubscription ? "sub-cell-muted" : ""}">${subscriptionText}</div></td>
                    <td><div class="geo-cell" title="${escapeHtml(geoLabel)}">${escapeHtml(geoCompact)}</div></td>
                    <td class="table-col-center"><span class="badge ${item.enabled ? "badge-soft-success" : "badge-soft-warning"}">${item.enabled ? "启用" : "停用"}</span></td>
                    <td class="table-col-center"><span class="badge ${aliveClass}">${alive}</span></td>
                    <td class="table-col-center"><span class="latency-chip ${item.latencyMs ? "" : "latency-chip-empty"}">${item.latencyMs ? `${item.latencyMs} ms` : "-"}</span></td>
                    <td class="table-col-center"><span class="count-chip">${requestCount}</span></td>
                    <td class="table-col-center"><span class="usage-stat-pair">${successCount} / ${failureCount}</span></td>
                    <td class="table-col-center"><span class="sub-cell">${formatDateTime(nodeStat.lastUsedAt)}</span></td>
                  </tr>
                `;
              })
              .join("")}
          </tbody>
        </table>
      </div>
    </div>
  `;
}

function renderNodeGroupEditor() {
  const title = el("node-group-dialog-title");
  const subtitle = el("node-group-dialog-subtitle");
  const saveButton = el("node-group-dialog-save");
  const nameInput = el("node-group-name");
  const portInput = el("node-group-port");
  const strategyInput = el("node-group-strategy");
  const enabledInput = el("node-group-enabled");
  const filterInput = el("node-group-node-filter");
  const subscriptionFilterInput = el("node-group-node-subscription-filter");
  const selectionFilterInput = el("node-group-node-selection-filter");
  const list = el("node-group-node-list");
  if (!title || !subtitle || !saveButton || !nameInput || !portInput || !strategyInput || !enabledInput || !filterInput || !subscriptionFilterInput || !selectionFilterInput || !list) {
    return;
  }
  const editing = nodeGroupState.dialogMode === "edit";
  title.textContent = editing ? "编辑分组" : "新增分组";
  subtitle.textContent = editing
    ? "保存时会同时更新分组资料和当前勾选的分组节点。"
    : "创建分组时可直接勾选节点，保存后立即建立分组关系。";
  saveButton.textContent = editing ? "保存分组" : "创建分组";

  nameInput.value = nodeGroupState.draftGroup.name || "";
  portInput.value = nodeGroupState.draftGroup.port || "";
  portInput.placeholder = editing ? "请输入分组端口" : "留空自动分配";
  strategyInput.value = nodeGroupState.draftGroup.strategy || "random";
  enabledInput.value = nodeGroupState.draftGroup.enabled || "true";
  filterInput.value = nodeGroupState.nodeFilter || "";
  renderNodeGroupSubscriptionOptions();
  subscriptionFilterInput.value = nodeGroupState.nodeSubscriptionFilter || "";
  selectionFilterInput.value = nodeGroupState.nodeSelectionFilter || "all";

  const keyword = String(nodeGroupState.nodeFilter || "").trim().toLowerCase();
  updateNodeGroupEditorSummary();

  const items = nodeGroupState.nodeOptions.filter(
    (item) =>
      nodeMatchesGroupFilter(item, keyword) &&
      nodeMatchesGroupSubscriptionFilter(item) &&
      nodeMatchesGroupSelectionFilter(item),
  );
  if (!items.length) {
    list.innerHTML = `<div class="node-group-node-empty">当前筛选条件下没有可选节点</div>`;
    return;
  }

  list.innerHTML = items
    .map((item) => {
      const checked = nodeGroupState.draftNodeIds.has(item.id);
      const geoLabel = formatGeoLabel(item);
      const subscription = item.sourceSubscriptionName || "手动导入";
      return `
        <label class="node-group-node-card">
          <input type="checkbox" data-node-group-node-id="${item.id}" ${checked ? "checked" : ""} />
          <div class="node-group-node-main">
            <div class="node-group-node-top">
              <div class="node-group-node-name">${escapeHtml(item.name || "-")}</div>
              <div class="node-group-node-meta">
                <span class="range-chip">${escapeHtml(item.port || "-")}</span>
                <span class="proto-chip">${escapeHtml(item.protocol || "-")}</span>
                <span class="badge ${item.enabled ? "badge-soft-success" : "badge-soft-warning"}">${item.enabled ? "启用" : "停用"}</span>
                <span class="badge ${item.alive ? "badge-soft-success" : "badge-soft-danger"}">${item.alive ? "在线" : "离线"}</span>
              </div>
            </div>
            <div class="node-group-node-subtitle">${escapeHtml(item.server || "-")}</div>
            <div class="node-group-node-subtitle node-group-node-subtitle-geo">归属地：${escapeHtml(geoLabel || "未检测归属地")}</div>
            <div class="node-group-node-subtitle">订阅：${escapeHtml(subscription)}</div>
          </div>
        </label>
      `;
    })
    .join("");
}

function updateNodeGroupEditorSummary() {
  const summary = el("node-group-summary");
  if (!summary) {
    return;
  }
  const selectedCount = nodeGroupState.draftNodeIds.size;
  const aliveCount = nodeGroupState.nodeOptions.filter((item) => nodeGroupState.draftNodeIds.has(item.id) && item.alive).length;
  summary.textContent = `已选 ${selectedCount} 个节点，其中在线 ${aliveCount} 个`;
}

function currentFilteredNodeGroupNodes() {
  const keyword = String(nodeGroupState.nodeFilter || "").trim().toLowerCase();
  return nodeGroupState.nodeOptions.filter(
    (item) =>
      nodeMatchesGroupFilter(item, keyword) &&
      nodeMatchesGroupSubscriptionFilter(item) &&
      nodeMatchesGroupSelectionFilter(item),
  );
}

async function loadNodeGroups() {
  const data = await apiFetch("/api/v1/admin/node-groups");
  nodeGroupState.items = data.items || [];
  if (!nodeGroupState.items.some((item) => Number(item.id) === Number(nodeGroupState.expandedId))) {
    nodeGroupState.expandedId = null;
  }
  renderNodeGroups(nodeGroupState.items);
}

async function loadNodeGroupNodeOptions() {
  const data = await apiFetch("/api/v1/admin/nodes?page=1&pageSize=5000");
  nodeGroupState.nodeOptions = data.items || [];
  renderNodeGroupEditor();
}

async function ensureNodeGroupDetail(id, force = false) {
  const groupID = Number(id);
  if (!force && nodeGroupState.detailCache.has(groupID)) {
    return nodeGroupState.detailCache.get(groupID);
  }
  const detail = await apiFetch(`/api/v1/admin/node-groups/${groupID}`);
  nodeGroupState.detailCache.set(groupID, detail);
  return detail;
}

async function openNodeGroupDialog(mode, id = null) {
  const dialog = el("node-group-dialog");
  if (!dialog) {
    return;
  }
  nodeGroupState.dialogMode = mode;
  nodeGroupState.nodeFilter = "";
  nodeGroupState.nodeSubscriptionFilter = "";
  nodeGroupState.nodeSelectionFilter = "all";
  if (mode === "edit" && id) {
    const [detail] = await Promise.all([ensureNodeGroupDetail(id, true), loadNodeGroupNodeOptions()]);
    nodeGroupState.editingId = Number(id);
    nodeGroupState.detail = detail;
    nodeGroupState.draftNodeIds = new Set(detail.nodeIds || []);
    nodeGroupState.draftGroup = createNodeGroupDraft(detail.group || {});
  } else {
    await loadNodeGroupNodeOptions();
    nodeGroupState.editingId = null;
    nodeGroupState.detail = null;
    nodeGroupState.draftNodeIds = new Set();
    nodeGroupState.draftGroup = createNodeGroupDraft();
  }
  renderNodeGroups(nodeGroupState.items);
  renderNodeGroupEditor();
  dialog.showModal();
}

async function refreshNodeGroupData() {
  const expandedId = nodeGroupState.expandedId;
  const editingId = nodeGroupState.editingId;
  nodeGroupState.detailCache = new Map();
  await Promise.all([loadNodeGroups(), loadNodeGroupNodeOptions()]);
  if (expandedId && nodeGroupState.items.some((item) => Number(item.id) === Number(expandedId))) {
    nodeGroupState.expandedId = Number(expandedId);
    await ensureNodeGroupDetail(expandedId, true);
  } else {
    nodeGroupState.expandedId = null;
  }
  if (editingId && nodeGroupState.items.some((item) => Number(item.id) === Number(editingId))) {
    nodeGroupState.detail = await ensureNodeGroupDetail(editingId, true);
  }
  renderNodeGroups(nodeGroupState.items);
  renderNodeGroupEditor();
}

function renderMihomoNodes(items) {
  const tbody = el("mihomo-table-body");
  if (!tbody) {
    return;
  }
  if (!items.length) {
    tbody.innerHTML = `<tr><td colspan="9" class="text-secondary">当前 config.yaml 暂无监听节点</td></tr>`;
    return;
  }

  tbody.innerHTML = items
    .map(
      (item) => `
        <tr>
          <td><div class="table-primary-cell">${escapeHtml(item.listenerName || "-")}</div></td>
          <td><div class="mihomo-listen-cell">${escapeHtml(item.listen || "-")} · ${escapeHtml(item.listenerType || "-")}</div></td>
          <td class="table-col-center"><code>${escapeHtml(item.port || "-")}</code></td>
          <td><div class="table-primary-cell node-name-cell">${escapeHtml(item.proxyName || "-")}</div></td>
          <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.proxyType || "-")}</span></td>
          <td><div class="sub-cell">${escapeHtml(item.proxyServer || "-")}</div></td>
          <td class="table-col-center"><span class="range-chip">${escapeHtml(item.proxyPort || "-")}</span></td>
          <td><span class="sub-cell">${escapeHtml(item.rule || "-")}</span></td>
          <td class="table-col-center"><span class="badge ${item.udp ? "badge-soft-success" : "badge-soft-muted"}">${item.udp ? "开启" : "关闭"}</span></td>
        </tr>
      `,
    )
    .join("");
}

async function loadMihomoConfig() {
  const params = new URLSearchParams();
  const keyword = el("mihomo-keyword").value.trim();
  if (keyword) {
    params.set("keyword", keyword);
  }
  params.set("page", String(mihomoPaging.page));
  params.set("pageSize", String(mihomoPaging.pageSize));
  const data = await apiFetch(`/api/v1/admin/mihomo-config?${params.toString()}`);
  const exists = Boolean(data.exists);
  el("mihomo-config-path").textContent = data.path || "-";
  el("mihomo-listener-total").textContent = String(data.listenerTotal || 0);
  el("mihomo-proxy-total").textContent = String(data.proxyTotal || 0);
  el("mihomo-updated-at").textContent = exists ? formatDateTime(data.updatedAt) : "未同步";
  renderMihomoNodes(data.items || []);
  renderTablePagination(
    mihomoPaging,
    "mihomo",
    Number(data.total || 0),
    Number(data.page || 1),
    Number(data.pageSize || mihomoPaging.pageSize),
  );
}

async function handleMihomoSync() {
  const data = await apiFetch("/api/v1/admin/mihomo-config/sync", {
    method: "POST",
  });
  await Promise.all([loadMihomoConfig(), loadActivities()]);
  showNotice(noticeMessage(`mihomo 配置已同步，当前 ${data.listenerCount || 0} 个监听节点`, data.warning), noticeTone(data.warning));
}

function renderNodeUsage(items) {
  const tbody = el("usage-table-body");
  if (!tbody) {
    return;
  }
  if (!items.length) {
    tbody.innerHTML = `<tr><td colspan="9" class="text-secondary">暂无节点用量数据</td></tr>`;
    return;
  }

  tbody.innerHTML = items
    .map(
      (item) => `
        <tr>
          <td><div class="table-primary-cell node-name-cell" title="${escapeHtml(item.nodeName || "-")}">${escapeHtml(item.nodeName || "-")}</div></td>
          <td><div class="sub-cell">${escapeHtml(item.sourceSubscriptionName || "手动导入")}</div></td>
          <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.protocol || "-")}</span></td>
          <td class="table-col-center"><span class="count-chip">${escapeHtml(item.requestCount || 0)}</span></td>
          <td class="table-col-center"><span class="usage-stat-pair">${escapeHtml(item.successCount || 0)} / ${escapeHtml(item.failureCount || 0)}</span></td>
          <td class="table-col-center"><span class="usage-bytes-chip">${escapeHtml(formatBytes(item.requestBytes))}</span></td>
          <td class="table-col-center"><span class="usage-bytes-chip">${escapeHtml(formatBytes(item.responseBytes))}</span></td>
          <td class="table-col-center"><span class="usage-bytes-chip usage-bytes-strong">${escapeHtml(formatBytes(item.totalBytes))}</span></td>
          <td class="table-col-center">${formatDateTime(item.lastUsedAt)}</td>
        </tr>
      `,
    )
    .join("");
}

async function loadNodeUsage() {
  const params = new URLSearchParams();
  const keyword = el("usage-keyword").value.trim();
  const subscriptionId = el("usage-subscription").value;
  const { startAt, endAt } = getRangeFilterState("usage");
  if (keyword) {
    params.set("keyword", keyword);
  }
  if (subscriptionId) {
    params.set("subscriptionId", subscriptionId);
  }
  if (startAt) {
    params.set("startAt", startAt);
  }
  if (endAt) {
    params.set("endAt", endAt);
  }
  params.set("page", String(usagePaging.page));
  params.set("pageSize", String(usagePaging.pageSize));
  const data = await apiFetch(`/api/v1/admin/nodes/usage?${params.toString()}`);
  const items = data.items || [];
  renderNodeUsage(items);
  renderTablePagination(usagePaging, "usage", Number(data.total || 0), Number(data.page || 1), Number(data.pageSize || usagePaging.pageSize));
  el("usage-summary-nodes").textContent = String(data.total || 0);
  const pageBytes = items.reduce((sum, item) => sum + Number(item.totalBytes || 0), 0);
  el("usage-summary-bytes").textContent = formatBytes(pageBytes);
}

function sessionStatusLabel(status) {
  switch (String(status || "").trim()) {
    case "success":
      return "成功";
    case "upstream_error":
      return "上游失败";
    case "upstream_connect_failed":
      return "连接失败";
    case "stream_error":
      return "传输失败";
    default:
      return status || "-";
  }
}

function sessionStatusClass(status) {
  switch (String(status || "").trim()) {
    case "success":
      return "badge-soft-success";
    case "upstream_error":
    case "upstream_connect_failed":
    case "stream_error":
      return "badge-soft-danger";
    default:
      return "badge-soft-muted";
  }
}

function renderProxySessions(items) {
  const tbody = el("sessions-table-body");
  if (!tbody) {
    return;
  }
  if (!items.length) {
    tbody.innerHTML = `<tr><td colspan="9" class="text-secondary">暂无会话日志</td></tr>`;
    return;
  }

  tbody.innerHTML = items
    .map((item) => {
      const target = item.targetHost ? `${item.targetHost}${item.targetPort ? `:${item.targetPort}` : ""}` : "-";
      const nodeLabel = item.nodeName || (item.nodePort ? `端口 ${item.nodePort}` : "-");
      const duration = item.durationMs ? `${item.durationMs} ms` : "-";
      return `
        <tr>
          <td class="table-col-center">${formatDateTime(item.createdAt)}</td>
          <td><div class="table-primary-cell session-node-cell" title="${escapeHtml(nodeLabel)}">${escapeHtml(nodeLabel)}</div></td>
          <td><div class="session-target-cell" title="${escapeHtml(target)}">${escapeHtml(target)}</div></td>
          <td class="table-col-center"><span class="proto-chip">${escapeHtml(item.protocol || "-")}</span></td>
          <td class="table-col-center"><span class="badge ${sessionStatusClass(item.status)}">${escapeHtml(sessionStatusLabel(item.status))}</span></td>
          <td class="table-col-center"><span class="latency-chip ${item.durationMs ? "" : "latency-chip-empty"}">${escapeHtml(duration)}</span></td>
          <td class="table-col-center"><span class="usage-bytes-chip">${escapeHtml(formatBytes(item.requestBytes))}</span></td>
          <td class="table-col-center"><span class="usage-bytes-chip">${escapeHtml(formatBytes(item.responseBytes))}</span></td>
          <td class="table-col-center"><span class="usage-bytes-chip usage-bytes-strong">${escapeHtml(formatBytes(item.totalBytes))}</span></td>
        </tr>
      `;
    })
    .join("");
}

async function loadProxySessions() {
  const params = new URLSearchParams();
  const target = el("sessions-target").value.trim();
  const protocol = el("sessions-protocol").value;
  const status = el("sessions-status").value;
  const { startAt, endAt } = getRangeFilterState("sessions");
  if (target) {
    params.set("target", target);
  }
  if (protocol) {
    params.set("protocol", protocol);
  }
  if (status) {
    params.set("status", status);
  }
  if (startAt) {
    params.set("startAt", startAt);
  }
  if (endAt) {
    params.set("endAt", endAt);
  }
  params.set("page", String(sessionPaging.page));
  params.set("pageSize", String(sessionPaging.pageSize));
  const data = await apiFetch(`/api/v1/admin/proxy-sessions?${params.toString()}`);
  const items = data.items || [];
  renderProxySessions(items);
  renderTablePagination(sessionPaging, "sessions", Number(data.total || 0), Number(data.page || 1), Number(data.pageSize || sessionPaging.pageSize));
  el("sessions-summary-total").textContent = String(data.total || 0);
  const pageBytes = items.reduce((sum, item) => sum + Number(item.totalBytes || 0), 0);
  el("sessions-summary-bytes").textContent = formatBytes(pageBytes);
}

async function handleSubscriptionCreate() {
  const payload = {
    name: el("subscription-name").value.trim(),
    url: el("subscription-url").value.trim(),
    enabled: el("subscription-enabled").value === "true",
  };
  await apiFetch("/api/v1/admin/subscriptions", {
    method: "POST",
    body: JSON.stringify(payload),
  });
  el("subscription-dialog").close();
  showNotice("订阅已创建", "success");
  await Promise.all([loadSubscriptions(), loadNodeSubscriptionOptions(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig()]);
}

async function handleNodeGroupDialogSave() {
  const editing = nodeGroupState.dialogMode === "edit";
  const payload = {
    name: el("node-group-name").value.trim(),
    port: Number(el("node-group-port").value || 0),
    enabled: el("node-group-enabled").value === "true",
    strategy: el("node-group-strategy").value || "random",
  };
  let groupId = nodeGroupState.editingId;

  if (editing) {
    if (!groupId) {
      throw new Error("分组不存在");
    }
    await apiFetch(`/api/v1/admin/node-groups/${groupId}`, {
      method: "PUT",
      body: JSON.stringify(payload),
    });
  } else {
    const group = await apiFetch("/api/v1/admin/node-groups", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    groupId = Number(group.id);
  }

  const nodeIds = Array.from(nodeGroupState.draftNodeIds);
  await apiFetch(`/api/v1/admin/node-groups/${groupId}/nodes`, {
    method: "PUT",
    body: JSON.stringify({ nodeIds }),
  });

  nodeGroupState.detailCache.delete(Number(groupId));
  if (!editing) {
    nodeGroupState.expandedId = Number(groupId);
  }
  el("node-group-dialog").close();
  showNotice(editing ? "分组已保存" : "分组已创建", "success");
  await Promise.all([refreshNodeGroupData(), loadActivities()]);
}

async function handleSubscriptionImport() {
  const name = el("import-subscription-name").value.trim();
  const url = el("import-subscription-url").value.trim();
  if (!name) {
    throw new Error("请先填写订阅名称");
  }
  if (!url) {
    throw new Error("请先填写订阅地址");
  }

  let subscriptionId = "";
  try {
    const created = await apiFetch("/api/v1/admin/subscriptions", {
      method: "POST",
      body: JSON.stringify({
        name,
        url,
        enabled: true,
      }),
    });
    subscriptionId = created.id;
  } catch (error) {
    const message = String(error?.message || "");
    if (!/UNIQUE|unique|已存在|exists/i.test(message)) {
      throw error;
    }
    const subs = await apiFetch("/api/v1/admin/subscriptions");
    const matched = (subs.items || []).find((item) => String(item.url || "").trim() === url);
    if (!matched?.id) {
      throw error;
    }
    subscriptionId = matched.id;
  }

  const data = await apiFetch(`/api/v1/admin/subscriptions/${subscriptionId}/import`, {
    method: "POST",
  });
  showNotice(noticeMessage(`订阅导入完成，新增 ${data.imported || 0} 条节点`, data.warning), noticeTone(data.warning));
  await Promise.all([loadSubscriptions(), loadNodeSubscriptionOptions(), loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
}

async function handleSingleNodeImport() {
  const advanced = parseSingleNodeAdvancedConfig();
  const node = {
    ...advanced,
    name: el("single-node-name").value.trim(),
    type: el("single-node-type").value,
    server: el("single-node-server").value.trim(),
    port: Number(el("single-node-port").value || 0),
  };
  const protocol = el("single-node-protocol").value.trim();
  if (protocol) {
    node.protocol = protocol;
  } else {
    delete node.protocol;
  }
  const data = await apiFetch("/api/v1/admin/import", {
    method: "POST",
    body: JSON.stringify({
      nodes: [node],
    }),
  });
  showNotice(noticeMessage(`节点导入完成，新增 ${data.imported || 0} 条`, data.warning), noticeTone(data.warning));
  await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
}

async function handleBatchImport() {
  const raw = el("nodes-json").value.trim();
  if (!raw) {
    throw new Error("请先填写导入内容");
  }
  const data = await apiFetch("/api/v1/admin/import", {
    method: "POST",
    body: JSON.stringify({
      raw,
    }),
  });
  showNotice(noticeMessage(`批量导入完成，新增 ${data.imported || 0} 条`, data.warning), noticeTone(data.warning));
  await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
}

async function handleBatchPreview() {
  const raw = el("nodes-json").value.trim();
  if (!raw) {
    throw new Error("请先填写导入内容");
  }
  const preview = await apiFetch("/api/v1/admin/import/preview", {
    method: "POST",
    body: JSON.stringify({ raw }),
  });
  renderBatchPreview(preview);
  showNotice(`预解析完成，识别到 ${preview.count || 0} 条节点`, "success");
}

function bindDialog() {
  const dialog = el("subscription-dialog");
  const openBtn = el("subscription-create-open");
  const closeBtn = el("subscription-dialog-cancel");
  const saveBtn = el("subscription-dialog-save");
  if (!dialog || !openBtn || !closeBtn || !saveBtn) {
    return;
  }
  const resetDialog = () => {
    el("subscription-name").value = "";
    el("subscription-url").value = "";
    el("subscription-enabled").value = "true";
  };
  openBtn.addEventListener("click", () => {
    resetDialog();
    dialog.showModal();
  });
  closeBtn.addEventListener("click", () => {
    dialog.close();
    resetDialog();
  });
  dialog.addEventListener("close", resetDialog);
  saveBtn.addEventListener("click", async () => {
    try {
      await withBusyButton(saveBtn, "保存中", () => handleSubscriptionCreate());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });

  const nodeGroupDialog = el("node-group-dialog");
  const nodeGroupOpenBtn = el("node-group-create-open");
  const nodeGroupCloseBtn = el("node-group-dialog-cancel");
  const nodeGroupCloseIconBtn = el("node-group-dialog-close");
  const nodeGroupSaveBtn = el("node-group-dialog-save");
  if (!nodeGroupDialog || !nodeGroupOpenBtn || !nodeGroupCloseBtn || !nodeGroupCloseIconBtn || !nodeGroupSaveBtn) {
    return;
  }
  nodeGroupOpenBtn.addEventListener("click", async () => {
    try {
      await openNodeGroupDialog("create");
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
  nodeGroupCloseBtn.addEventListener("click", () => {
    nodeGroupDialog.close();
  });
  nodeGroupCloseIconBtn.addEventListener("click", () => {
    nodeGroupDialog.close();
  });
  nodeGroupDialog.addEventListener("close", clearNodeGroupEditor);
  nodeGroupSaveBtn.addEventListener("click", async () => {
    try {
      await withBusyButton(nodeGroupSaveBtn, "保存中", () => handleNodeGroupDialogSave());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
}

function confirmDangerAction({ title, desc, note, confirmText = "确认删除" }) {
  const dialog = el("confirm-dialog");
  const titleEl = el("confirm-dialog-title");
  const descEl = el("confirm-dialog-desc");
  const noteEl = el("confirm-dialog-note");
  const cancelBtn = el("confirm-dialog-cancel");
  const confirmBtn = el("confirm-dialog-confirm");
  if (!dialog || !titleEl || !descEl || !noteEl || !cancelBtn || !confirmBtn) {
    return Promise.resolve(window.confirm(desc || title || "确认执行这个操作吗？"));
  }

  titleEl.textContent = title || "确认操作";
  descEl.textContent = desc || "请确认是否继续执行。";
  noteEl.textContent = note || "删除后将立即生效，且无法自动恢复。";
  confirmBtn.textContent = confirmText;

  return new Promise((resolve) => {
    const cleanup = () => {
      cancelBtn.removeEventListener("click", onCancel);
      confirmBtn.removeEventListener("click", onConfirm);
      dialog.removeEventListener("cancel", onCancel);
    };
    const closeDialog = () => {
      if (dialog.open) {
        dialog.close();
      }
    };
    const onCancel = () => {
      cleanup();
      closeDialog();
      resolve(false);
    };
    const onConfirm = () => {
      cleanup();
      closeDialog();
      resolve(true);
    };

    cancelBtn.addEventListener("click", onCancel, { once: true });
    confirmBtn.addEventListener("click", onConfirm, { once: true });
    dialog.addEventListener("cancel", onCancel, { once: true });
    dialog.showModal();
  });
}

function bindNodeGroups() {
  const nameInput = el("node-group-name");
  const portInput = el("node-group-port");
  const strategyInput = el("node-group-strategy");
  const enabledInput = el("node-group-enabled");
  const filterInput = el("node-group-node-filter");
  const subscriptionFilterInput = el("node-group-node-subscription-filter");
  const selectionFilterInput = el("node-group-node-selection-filter");
  const resetBtn = el("node-group-node-reset");
  const selectFilteredBtn = el("node-group-select-filtered");
  const nodeList = el("node-group-node-list");
  if (!nameInput || !portInput || !strategyInput || !enabledInput || !filterInput || !subscriptionFilterInput || !selectionFilterInput || !resetBtn || !selectFilteredBtn || !nodeList) {
    return;
  }

  nameInput.addEventListener("input", () => {
    nodeGroupState.draftGroup.name = nameInput.value || "";
  });
  portInput.addEventListener("input", () => {
    nodeGroupState.draftGroup.port = portInput.value || "";
  });
  strategyInput.addEventListener("change", () => {
    nodeGroupState.draftGroup.strategy = strategyInput.value || "random";
  });
  enabledInput.addEventListener("change", () => {
    nodeGroupState.draftGroup.enabled = enabledInput.value || "true";
  });
  filterInput.addEventListener("input", () => {
    nodeGroupState.nodeFilter = filterInput.value || "";
    renderNodeGroupEditor();
  });
  subscriptionFilterInput.addEventListener("change", () => {
    nodeGroupState.nodeSubscriptionFilter = subscriptionFilterInput.value || "";
    renderNodeGroupEditor();
  });
  selectionFilterInput.addEventListener("change", () => {
    nodeGroupState.nodeSelectionFilter = selectionFilterInput.value || "all";
    renderNodeGroupEditor();
  });
  resetBtn.addEventListener("click", () => {
    nodeGroupState.nodeFilter = "";
    nodeGroupState.nodeSubscriptionFilter = "";
    nodeGroupState.nodeSelectionFilter = "all";
    filterInput.value = "";
    subscriptionFilterInput.value = "";
    selectionFilterInput.value = "all";
    renderNodeGroupEditor();
  });
  selectFilteredBtn.addEventListener("click", () => {
    const items = currentFilteredNodeGroupNodes();
    if (!items.length) {
      showNotice("当前筛选条件下没有可选节点", "warning");
      return;
    }
    items.forEach((item) => {
      nodeGroupState.draftNodeIds.add(item.id);
    });
    renderNodeGroupEditor();
    showNotice(`已全选当前筛选结果，共 ${items.length} 个节点`, "success");
  });
  nodeList.addEventListener("change", (event) => {
    const target = event.target;
    if (!(target instanceof HTMLInputElement) || target.type !== "checkbox") {
      return;
    }
    const id = target.dataset.nodeGroupNodeId;
    if (!id) {
      return;
    }
    if (target.checked) {
      nodeGroupState.draftNodeIds.add(id);
    } else {
      nodeGroupState.draftNodeIds.delete(id);
    }
    renderNodeGroupEditor();
  });
}

function bindFilters() {
  const debouncedLoadSubscriptions = debounce(() => loadSubscriptions().catch((error) => showNotice(error.message, "danger")));
  const debouncedLoadNodes = debounce(() => {
    nodePaging.page = 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  const debouncedLoadMihomo = debounce(() => {
    mihomoPaging.page = 1;
    loadMihomoConfig().catch((error) => showNotice(error.message, "danger"));
  });
  const debouncedLoadUsage = debounce(() => {
    usagePaging.page = 1;
    loadNodeUsage().catch((error) => showNotice(error.message, "danger"));
  });
  const debouncedLoadSessions = debounce(() => {
    sessionPaging.page = 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });

  el("subscriptions-keyword").addEventListener("input", debouncedLoadSubscriptions);
  el("subscriptions-enabled").addEventListener("change", () => loadSubscriptions().catch((error) => showNotice(error.message, "danger")));
  el("nodes-keyword").addEventListener("input", debouncedLoadNodes);
  el("nodes-location").addEventListener("input", debouncedLoadNodes);
  el("mihomo-keyword").addEventListener("input", debouncedLoadMihomo);
  el("nodes-protocol").addEventListener("change", () => {
    nodePaging.page = 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  el("nodes-subscription").addEventListener("change", () => {
    nodePaging.page = 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  el("nodes-alive").addEventListener("change", () => {
    nodePaging.page = 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  el("usage-keyword").addEventListener("input", debouncedLoadUsage);
  el("usage-subscription").addEventListener("change", () => {
    usagePaging.page = 1;
    loadNodeUsage().catch((error) => showNotice(error.message, "danger"));
  });
  el("sessions-target").addEventListener("input", debouncedLoadSessions);
  el("sessions-protocol").addEventListener("change", () => {
    sessionPaging.page = 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });
  el("sessions-status").addEventListener("change", () => {
    sessionPaging.page = 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });
  el("nodes-reset").addEventListener("click", () => {
    el("nodes-keyword").value = "";
    el("nodes-location").value = "";
    el("nodes-protocol").value = "";
    el("nodes-subscription").value = "";
    el("nodes-alive").value = "";
    nodePaging.page = 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  el("mihomo-reset").addEventListener("click", () => {
    el("mihomo-keyword").value = "";
    mihomoPaging.page = 1;
    loadMihomoConfig().catch((error) => showNotice(error.message, "danger"));
  });
  el("usage-reset").addEventListener("click", () => {
    el("usage-keyword").value = "";
    el("usage-subscription").value = "";
    clearRangeFilterInput("usage-range", "usage");
    usagePaging.page = 1;
    loadNodeUsage().catch((error) => showNotice(error.message, "danger"));
  });
  el("sessions-reset").addEventListener("click", () => {
    el("sessions-target").value = "";
    el("sessions-protocol").value = "";
    el("sessions-status").value = "";
    clearRangeFilterInput("sessions-range", "sessions");
    sessionPaging.page = 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });
  el("nodes-page-prev").addEventListener("click", () => {
    if (nodePaging.page <= 1) {
      return;
    }
    nodePaging.page -= 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  el("nodes-page-next").addEventListener("click", () => {
    const totalPages = Math.max(1, Math.ceil((nodePaging.total || 0) / nodePaging.pageSize));
    if (nodePaging.page >= totalPages) {
      return;
    }
    nodePaging.page += 1;
    loadNodes().catch((error) => showNotice(error.message, "danger"));
  });
  el("mihomo-page-prev").addEventListener("click", () => {
    if (mihomoPaging.page <= 1) {
      return;
    }
    mihomoPaging.page -= 1;
    loadMihomoConfig().catch((error) => showNotice(error.message, "danger"));
  });
  el("mihomo-page-next").addEventListener("click", () => {
    const totalPages = Math.max(1, Math.ceil((mihomoPaging.total || 0) / mihomoPaging.pageSize));
    if (mihomoPaging.page >= totalPages) {
      return;
    }
    mihomoPaging.page += 1;
    loadMihomoConfig().catch((error) => showNotice(error.message, "danger"));
  });
  el("usage-page-prev").addEventListener("click", () => {
    if (usagePaging.page <= 1) {
      return;
    }
    usagePaging.page -= 1;
    loadNodeUsage().catch((error) => showNotice(error.message, "danger"));
  });
  el("usage-page-next").addEventListener("click", () => {
    const totalPages = Math.max(1, Math.ceil((usagePaging.total || 0) / usagePaging.pageSize));
    if (usagePaging.page >= totalPages) {
      return;
    }
    usagePaging.page += 1;
    loadNodeUsage().catch((error) => showNotice(error.message, "danger"));
  });
  el("sessions-page-prev").addEventListener("click", () => {
    if (sessionPaging.page <= 1) {
      return;
    }
    sessionPaging.page -= 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });
  el("sessions-page-next").addEventListener("click", () => {
    const totalPages = Math.max(1, Math.ceil((sessionPaging.total || 0) / sessionPaging.pageSize));
    if (sessionPaging.page >= totalPages) {
      return;
    }
    sessionPaging.page += 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });
  el("nodes-check-all").addEventListener("click", async () => {
    const button = el("nodes-check-all");
    try {
      const data = await withBusyButton(button, "检测中", () =>
        apiFetch("/api/v1/admin/nodes/check", {
          method: "POST",
          body: JSON.stringify({ ids: [] }),
        }),
      );
      showNotice(`检测完成，可用 ${data.alive || 0} / ${data.checked || 0}`, "success");
      await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadProxySessions(), refreshNodeGroupData()]);
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
  el("mihomo-sync").addEventListener("click", async () => {
    const button = el("mihomo-sync");
    try {
      await withBusyButton(button, "同步中", () => handleMihomoSync());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
}

function bindRangePickers() {
  initRangePicker("usage-range", "usage", () => {
    usagePaging.page = 1;
    loadNodeUsage().catch((error) => showNotice(error.message, "danger"));
  });
  initRangePicker("sessions-range", "sessions", () => {
    sessionPaging.page = 1;
    loadProxySessions().catch((error) => showNotice(error.message, "danger"));
  });
}

function bindImports() {
  el("import-subscription-submit").addEventListener("click", async () => {
    const button = el("import-subscription-submit");
    try {
      await withBusyButton(button, "导入中", () => handleSubscriptionImport());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });

  el("single-node-submit").addEventListener("click", async () => {
    const button = el("single-node-submit");
    try {
      await withBusyButton(button, "导入中", () => handleSingleNodeImport());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });

  el("import-batch-submit").addEventListener("click", async () => {
    const button = el("import-batch-submit");
    try {
      await withBusyButton(button, "导入中", () => handleBatchImport());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });

  el("import-batch-preview").addEventListener("click", async () => {
    const button = el("import-batch-preview");
    try {
      await withBusyButton(button, "解析中", () => handleBatchPreview());
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
}

function bindSettings() {
  const saveBtn = el("node-check-save");
  const runBtn = el("node-check-run-now");
  const logCleanupSaveBtn = el("log-cleanup-save");
  if (!saveBtn || !runBtn || !logCleanupSaveBtn) {
    return;
  }

  saveBtn.addEventListener("click", async () => {
    try {
      await withBusyButton(saveBtn, "保存中", async () => {
        await saveNodeCheckSettings();
      });
      showNotice("检测配置已保存", "success");
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });

  runBtn.addEventListener("click", async () => {
    try {
      await withBusyButton(runBtn, "执行中", async () => {
        await runNodeCheckNow();
      });
      showNotice("节点检测已执行", "success");
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });

  logCleanupSaveBtn.addEventListener("click", async () => {
    try {
      await withBusyButton(logCleanupSaveBtn, "保存中", async () => {
        await saveLogCleanupSettings();
      });
      showNotice("日志清理配置已保存", "success");
      await loadNodeCheckSettings();
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
}

function bindAuth() {
  const loginBtn = el("admin-auth-submit");
  const logoutBtn = el("admin-auth-logout");
  const keyInput = el("admin-auth-key");
  if (loginBtn) {
    loginBtn.addEventListener("click", async () => {
      try {
        await withBusyButton(loginBtn, "登录中", async () => {
          await loginAdmin();
          await loadAppData();
        });
        showNotice("登录成功", "success");
        if (keyInput) {
          keyInput.value = "";
        }
      } catch (error) {
        showNotice(error.message, "danger");
      }
    });
  }
  if (keyInput) {
    keyInput.addEventListener("keydown", async (event) => {
      if (event.key !== "Enter") {
        return;
      }
      event.preventDefault();
      loginBtn?.click();
    });
  }
  if (logoutBtn) {
    logoutBtn.addEventListener("click", async () => {
      try {
        await logoutAdmin();
        showNotice("已退出登录", "success");
      } catch (error) {
        showNotice(error.message, "danger");
      }
    });
  }
}

function bindTableActions() {
  document.addEventListener("click", async (event) => {
    const button = event.target.closest("[data-action]");
    if (!button) {
      return;
    }

    const action = button.dataset.action;
    const id = button.dataset.id;
    const enabled = button.dataset.enabled === "true";

    try {
      switch (action) {
        case "subscription-copy-url":
          await copyText(button.dataset.url, "订阅地址已复制");
          break;
        case "subscription-import":
          {
            const data = await withBusyButton(button, "导入中", () => apiFetch(`/api/v1/admin/subscriptions/${id}/import`, { method: "POST" }));
            showNotice(noticeMessage("订阅导入完成", data.warning), noticeTone(data.warning));
          }
          await Promise.all([loadSubscriptions(), loadNodeSubscriptionOptions(), loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
          break;
        case "subscription-toggle":
          {
            const data = await withBusyButton(button, "更新中", () =>
            apiFetch(`/api/v1/admin/subscriptions/${id}/enabled`, {
              method: "PATCH",
              body: JSON.stringify({ enabled: !enabled }),
            }),
            );
            showNotice(noticeMessage("订阅状态已更新", data.warning), noticeTone(data.warning));
          }
          await Promise.all([loadSubscriptions(), loadNodeSubscriptionOptions(), loadSummary(), loadActivities(), loadNodeUsage(), loadNodes(), loadMihomoConfig(), refreshNodeGroupData()]);
          break;
        case "subscription-delete-nodes":
          if (!(await confirmDangerAction({
            title: "删除订阅节点",
            desc: `确认删除「${button.dataset.name || "该订阅"}」导入的所有节点吗？`,
            note: "这会删除该订阅写入节点池的全部节点记录，但不会删除订阅本身。",
            confirmText: "确认删除节点",
          }))) {
            return;
          }
          {
            const data = await withBusyButton(button, "删除中", () => apiFetch(`/api/v1/admin/subscriptions/${id}/nodes`, { method: "DELETE" }));
            showNotice(noticeMessage(`已删除 ${data.deleted || 0} 条订阅节点`, data.warning), noticeTone(data.warning));
            await Promise.all([loadSubscriptions(), loadNodeSubscriptionOptions(), loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
          }
          break;
        case "subscription-delete":
          if (!window.confirm("确认删除这个订阅吗？")) {
            return;
          }
          await withBusyButton(button, "删除中", () => apiFetch(`/api/v1/admin/subscriptions/${id}`, { method: "DELETE" }));
          showNotice("订阅已删除", "success");
          await Promise.all([loadSubscriptions(), loadNodeSubscriptionOptions(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
          break;
        case "node-toggle":
          {
            const data = await withBusyButton(button, "更新中", () =>
            apiFetch(`/api/v1/admin/nodes/${id}/enabled`, {
              method: "PATCH",
              body: JSON.stringify({ enabled: !enabled }),
            }),
            );
            showNotice(noticeMessage("节点状态已更新", data.warning), noticeTone(data.warning));
          }
          await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadMihomoConfig(), refreshNodeGroupData()]);
          break;
        case "node-check": {
          const data = await withBusyButton(button, "检测中", () =>
            apiFetch(`/api/v1/admin/nodes/${id}/check`, {
              method: "POST",
            }),
          );
          const tone = data.alive ? "success" : "warning";
          const geoLabel = formatGeoLabel(data.node || {});
          const geoText = geoLabel !== "-" ? `，归属地 ${geoLabel}` : "";
          showNotice(data.alive ? `节点在线${geoText}` : `节点离线${data.error ? `：${data.error}` : ""}`, tone);
          await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadProxySessions(), refreshNodeGroupData()]);
          break;
        }
        case "node-delete":
          if (!window.confirm("确认删除这个节点吗？")) {
            return;
          }
          {
            const data = await withBusyButton(button, "删除中", () => apiFetch(`/api/v1/admin/nodes/${id}`, { method: "DELETE" }));
            showNotice(noticeMessage("节点已删除", data.warning), noticeTone(data.warning));
          }
          await Promise.all([loadNodes(), loadSummary(), loadActivities(), loadNodeUsage(), loadProxySessions(), loadMihomoConfig(), refreshNodeGroupData()]);
          break;
        case "node-group-expand":
          if (Number(nodeGroupState.expandedId) === Number(id)) {
            nodeGroupState.expandedId = null;
            renderNodeGroups(nodeGroupState.items);
            break;
          }
          nodeGroupState.expandedId = Number(id);
          renderNodeGroups(nodeGroupState.items);
          await ensureNodeGroupDetail(id, true);
          renderNodeGroups(nodeGroupState.items);
          break;
        case "node-group-edit":
          await openNodeGroupDialog("edit", id);
          break;
        case "node-group-toggle": {
          const group = nodeGroupState.items.find((item) => Number(item.id) === Number(id));
          if (!group) {
            throw new Error("分组不存在");
          }
          await withBusyButton(button, "更新中", () =>
            apiFetch(`/api/v1/admin/node-groups/${id}`, {
              method: "PUT",
              body: JSON.stringify({
                name: group.name,
                port: group.port,
                enabled: !enabled,
                strategy: group.strategy || "random",
              }),
            }),
          );
          showNotice("分组状态已更新", "success");
          nodeGroupState.detailCache.delete(Number(id));
          await Promise.all([refreshNodeGroupData(), loadActivities()]);
          break;
        }
        case "node-group-delete":
          if (!(await confirmDangerAction({
            title: "删除分组",
            desc: `确认删除「${button.dataset.name || "该分组"}」吗？`,
            note: "删除分组只会移除分组及分组关系，不会删除节点本身。",
            confirmText: "确认删除分组",
          }))) {
            return;
          }
          await withBusyButton(button, "删除中", () => apiFetch(`/api/v1/admin/node-groups/${id}`, { method: "DELETE" }));
          if (Number(nodeGroupState.expandedId) === Number(id)) {
            nodeGroupState.expandedId = null;
          }
          if (Number(nodeGroupState.editingId) === Number(id) && el("node-group-dialog")?.open) {
            el("node-group-dialog").close();
          }
          showNotice("分组已删除", "success");
          await Promise.all([refreshNodeGroupData(), loadActivities()]);
          break;
        default:
          break;
      }
    } catch (error) {
      showNotice(error.message, "danger");
    }
  });
}

async function loadAppData() {
  await Promise.all([
    loadSummary(),
    loadSubscriptions(),
    loadNodeGroups(),
    loadNodeSubscriptionOptions(),
    loadNodeGroupNodeOptions(),
    loadNodes(),
    loadMihomoConfig(),
    loadNodeUsage(),
    loadProxySessions(),
    loadActivities(),
    loadNodeCheckSettings(),
  ]);
}

async function boot() {
  enhanceApiDocCopyButtons();
  bindApiDocTabs();
  bindFormGuards();
  bindAuth();
  bindSectionSwitching();
  bindRangePickers();
  bindJsonActions();
  bindSingleNodeAdvancedEditor();
  bindDialog();
  bindNodeGroups();
  bindFilters();
  bindImports();
  bindSettings();
  bindTableActions();
  setActiveSection(window.location.hash.replace("#", "") || "overview");
  const auth = await fetchAuthStatus();
  if (!auth.enabled || auth.authenticated) {
    await loadAppData();
  }
}

document.addEventListener("DOMContentLoaded", () => {
  boot().catch((error) => showNotice(error.message, "danger"));
});
