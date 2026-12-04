#!/usr/bin/env node
// 从 BuildAdmin PHP 源码确定性地生成 Go 版种子 SQL。
//
// 输入（只读）：
//   buildadmin/database/migrations/20230620180916_install_data.php  基线数据
//   20230622221507_version200.php   menu_rule→admin_rule 更名后的规则改写
//   20230905060702_version202.php   dashboard 规则规范化 + 新增查看按钮
//   20231112093414_version205.php   config_quick_entrance 值改为规则 name
//   20231229043002_version206.php   新增 backend_entrance 配置
//   20260916091309_version239.php   新增 ai 配置组
//
// 输出：cmd/migrate/migration/000002_seed.up.sql（表名用 __PREFIX__ 占位符）。
//
// 用法：node tools/gen_seed.js > cmd/migrate/migration/000002_seed.up.sql
'use strict';
const fs = require('fs');
const path = require('path');

const ROOT = path.resolve(__dirname, '..');
const MIG = path.join(ROOT, 'buildadmin/database/migrations');
const SRC = path.join(MIG, '20230620180916_install_data.php');

// ---------- PHP 数组解析（仅需覆盖 install_data 的扁平 `'k' => v` 形态） ----------

function findRowsBlocks(src) {
  // 按 public function 切块，块内提取 `$rows = [ ... ];`
  const out = {};
  const fnRe = /public function (\w+)\([^)]*\)[^{]*\{([\s\S]*?)\n    \}/g;
  let m;
  while ((m = fnRe.exec(src)) !== null) {
    const [, name, body] = m;
    const start = body.indexOf('$rows');
    if (start < 0) continue;
    const lb = body.indexOf('[', body.indexOf('=', start));
    const block = matchBracket(body, lb);
    out[name] = parsePhpArray(block);
  }
  return out;
}

// matchBracket：返回与 body[i] 处 '[' 匹配的片段（含首尾括号）。
function matchBracket(s, i) {
  let depth = 0;
  let inStr = false;
  for (let j = i; j < s.length; j++) {
    const ch = s[j];
    if (inStr) {
      if (ch === '\\') { j++; continue; }
      if (ch === "'") inStr = false;
      continue;
    }
    if (ch === "'") { inStr = true; continue; }
    if (ch === '[') depth++;
    else if (ch === ']') {
      depth--;
      if (depth === 0) return s.slice(i, j + 1);
    }
  }
  throw new Error('unbalanced brackets');
}

// parsePhpArray：解析 $rows 为 [{k:v}]（顶层是行数组，行是 key=>value 数组）。
function parsePhpArray(text) {
  const inner = text.trim().replace(/^\[/, '').replace(/\]$/, '');
  const items = splitTopLevel(inner);
  return items.filter(x => x.trim() !== '').map(item => {
    const row = {};
    const pairs = splitTopLevel(item.trim().replace(/^\[/, '').replace(/\]$/, ''));
    for (const pair of pairs) {
      if (!pair.trim()) continue;
      const arrow = findTopLevelArrow(pair);
      const key = parsePhpValue(pair.slice(0, arrow).trim());
      const val = parsePhpValue(pair.slice(arrow + 2).trim());
      row[key] = val;
    }
    return row;
  });
}

// splitTopLevel：按逗号切分顶层元素（忽略字符串/嵌套括号内的逗号）。
function splitTopLevel(s) {
  const parts = [];
  let depth = 0, inStr = false, cur = '';
  for (let i = 0; i < s.length; i++) {
    const ch = s[i];
    if (inStr) {
      cur += ch;
      if (ch === '\\') { cur += s[++i]; continue; }
      if (ch === "'") inStr = false;
      continue;
    }
    if (ch === "'") { inStr = true; cur += ch; continue; }
    if (ch === '[' || ch === '(') { depth++; cur += ch; continue; }
    if (ch === ']' || ch === ')') { depth--; cur += ch; continue; }
    if (ch === ',' && depth === 0) { parts.push(cur); cur = ''; continue; }
    cur += ch;
  }
  if (cur.trim()) parts.push(cur);
  return parts;
}

function findTopLevelArrow(s) {
  let depth = 0, inStr = false;
  for (let i = 0; i < s.length; i++) {
    const ch = s[i];
    if (inStr) {
      if (ch === '\\') { i++; continue; }
      if (ch === "'") inStr = false;
      continue;
    }
    if (ch === "'") { inStr = true; continue; }
    if (ch === '[') depth++;
    else if (ch === ']') depth--;
    else if (ch === '=' && depth === 0 && s[i + 1] === '>') return i;
  }
  throw new Error('no => found in: ' + s.slice(0, 80));
}

function parsePhpValue(tok) {
  tok = tok.trim().replace(/,$/, '').trim();
  if (tok.startsWith("'")) {
    const body = tok.slice(1, tok.lastIndexOf("'"));
    return body.replace(/\\'/g, "'").replace(/\\\\/g, '\\');
  }
  if (tok === '$this->nowTime') return '__NOW__';
  if (tok.startsWith('date(')) return '__TODAY__';
  if (/^-?\d+$/.test(tok)) return parseInt(tok, 10);
  throw new Error('unsupported php value: ' + tok);
}

// ---------- 版本迁移的数据改写（逐条对照 PHP 源码移植） ----------

const renameTime = r => {
  if ('updatetime' in r) { r.update_time = r.updatetime; delete r.updatetime; }
  if ('createtime' in r) { r.create_time = r.createtime; delete r.createtime; }
};

function main() {
  const src = fs.readFileSync(SRC, 'utf8');
  const data = findRowsBlocks(src);
  // 时间列均为 bigint unix 秒（v200 迁移后口径），输出数字而非时间串。
  const NOW = Math.floor(Date.now() / 1000);

  const tables = {};

  // admin：补密码（bcrypt of 123456，占位符 __ADMIN_BCRYPT__，见 README）与状态。
  tables.admin = data.admin.map(r => ({ ...r,
    password: '__ADMIN_BCRYPT__', salt: '', status: 'enable',
    login_failure: 0, last_login_time: null, last_login_ip: '', motto: '', avatar: '',
  }));
  tables.admin.forEach(renameTime);

  tables.admin_group = data.adminGroup.map(r => ({ ...r, status: r.status ?? 1 }));
  tables.admin_group.forEach(renameTime);

  tables.admin_group_access = data.adminGroupAccess;

  // admin_rule（install 建表名为 menu_rule，v200 更名为 admin_rule，行内容按迁移改写）。
  const rules = data.menuRule.map(r => ({ ...r, status: r.status ?? 1 }));
  rules.forEach(renameTime);
  // v200: auth/menu → auth/rule 系列改名 + 组件路径 + 两条 remark 占位键。
  for (const r of rules) {
    if (r.name === 'auth/menu') { r.name = 'auth/rule'; r.path = 'auth/rule'; r.component = '/src/views/backend/auth/rule/index.vue'; }
    if (typeof r.name === 'string' && r.name.startsWith('auth/menu/')) r.name = r.name.replace('auth/menu/', 'auth/rule/');
    if (r.name === 'dashboard/dashboard' || r.name === 'routine/attachment') r.remark = 'Remark lang';
  }
  // v202: dashboard/dashboard → dashboard，新增 dashboard/index 按钮；
  //       含 dashboardId 的分组 rules 追加新按钮 id。
  const dash = rules.find(r => r.name === 'dashboard/dashboard');
  if (dash) {
    dash.name = 'dashboard';
    const maxId = Math.max(...rules.map(r => r.id || 0));
    const btnId = maxId + 1;
    rules.push({ pid: dash.id, type: 'button', title: '查看', name: 'dashboard/index',
      status: 1, weigh: 0, path: '', icon: '', url: '', component: '', remark: '',
      create_time: NOW, update_time: NOW, id: btnId });
    for (const g of tables.admin_group) {
      if (typeof g.rules === 'string' && g.rules.split(',').includes(String(dash.id))) {
        g.rules = g.rules.replace(/,+$/, '') + ',' + btnId;
      }
    }
  }
  for (const r of rules) {
    if (r.name === 'buildadmin/buildadmin') r.name = 'buildadmin';
  }
  tables.admin_rule = rules;

  // config：v205 快捷入口路径→规则 name；v206 backend_entrance；v239 ai 组。
  const configs = data.config.map(r => ({ ...r }));
  configs.forEach(renameTime);
  const byName = Object.fromEntries(configs.map(c => [c.name, c]));
  if (byName.config_quick_entrance && typeof byName.config_quick_entrance.value === 'string') {
    const v = JSON.parse(byName.config_quick_entrance.value);
    for (const item of v) {
      if (typeof item.value === 'string' && item.value.startsWith('/admin/')) {
        const hit = rules.find(r => r.path === item.value.slice(7));
        if (hit) item.value = hit.name;
      }
    }
    byName.config_quick_entrance.value = JSON.stringify(v);
  }
  // 原版 site_name 种子是占位串「站点名称」，前台顶部会原样显示；改为演示站名 BuildAdmin。
  if (byName.site_name && byName.site_name.value === '站点名称') byName.site_name.value = 'BuildAdmin';

  configs.push({ name: 'backend_entrance', group: 'basics', title: 'Backend entrance',
    type: 'string', value: '/admin', rule: 'required', weigh: 1 });
  if (!byName.config_group) throw new Error('config_group row missing');
  {
    const groups = JSON.parse(byName.config_group.value);
    if (!groups.some(g => g.key === 'ai')) groups.push({ key: 'ai', value: 'AI' });
    byName.config_group.value = JSON.stringify(groups);
  }
  // v239 的 Config::addConfigGroup('ai','AI') 等价（上面已并入 config_group），再加 4 行 ai 配置。
  configs.push(
    { name: 'ai_api_url', group: 'ai', title: 'API URL', type: 'string', value: '', rule: 'required', weigh: 9,
      tip: '请填写 OpenAI Responses API 兼容的 URL，如: https://api.deepseek.com/responses' },
    { name: 'ai_api_key', group: 'ai', title: 'API Key', type: 'password', value: '', rule: 'required', weigh: 8, tip: '' },
    { name: 'ai_model_list', group: 'ai', title: 'Model list', type: 'array',
      value: '[{"key":"DeepSeek V4 Pro","value":"deepseek-v4-pro"}]', rule: 'required', weigh: 7, tip: '' },
    { name: 'ai_default_model', group: 'ai', title: 'Default model', type: 'hidden',
      value: 'deepseek-v4-pro', rule: 'required', weigh: 7, tip: '' },
  );
  tables.config = configs;

  tables.security_data_recycle = data.securityDataRecycle.map(r => ({ ...r, status: r.status ?? 1, connection: '' }));
  tables.security_data_recycle.forEach(renameTime);
  tables.security_sensitive_data = data.securitySensitiveData.map(r => ({ ...r, status: r.status ?? 1, connection: '' }));
  tables.security_sensitive_data.forEach(renameTime);

  // PHP 种子会员不带密码（空串，登录前需重置），保持一致。
  // 原版 install_data 未写 join_time（NULL），工作台「刚刚加入的会员」会算出天文数字天；
  // 以注册时间补为本次安装时间。
  tables.user = data.user.map(r => ({ ...r,
    password: '', salt: '', motto: '', avatar: '', money: 0, score: 0,
    join_time: '__NOW__', join_ip: '127.0.0.1',
  }));
  tables.user.forEach(renameTime);
  tables.user_group = data.userGroup.map(r => ({ ...r, status: r.status ?? 1 }));
  tables.user_group.forEach(renameTime);
  tables.user_rule = data.userRule.map(r => ({ ...r, status: r.status ?? 1 }));
  tables.user_rule.forEach(renameTime);

  // ---------- SQL 输出 ----------
  const out = [];
  out.push(`-- 由 tools/gen_seed.js 从 buildadmin/database/migrations/20230620180916_install_data.php`);
  out.push(`-- 及 version200/202/205/206/239 的数据改写确定性生成；请勿手工编辑。`);
  out.push(`-- 生成时间基准（__NOW__）：${NOW}`);
  out.push(``);
  const order = ['admin', 'admin_group', 'admin_group_access', 'admin_rule', 'config',
    'user', 'user_group', 'user_rule', 'security_data_recycle', 'security_sensitive_data'];
  for (const t of order) {
    const rows = tables[t];
    if (!rows || !rows.length) continue;
    for (const r of rows) {
      // 每行只输出自己拥有的列，缺省列交给 DDL 默认值（NOT NULL 列写 NULL 会报错）。
      const rowCols = Object.keys(r);
      const vals = rowCols.map(c => {
        let v = r[c];
        if (v === null) return 'NULL';
        if (v === '__NOW__') return String(NOW);
        if (v === '__TODAY__') return `CURDATE()`;
        if (typeof v === 'number') return String(v);
        if (typeof v === 'string') return sqlStr(v);
        return sqlStr(JSON.stringify(v));
      });
      out.push(`INSERT INTO \`__PREFIX__${t}\` (${rowCols.map(c => '`' + c + '`').join(', ')}) VALUES (${vals.join(', ')});`);
    }
    out.push('');
  }
  process.stdout.write(out.join('\n'));
}

function sqlStr(s) {
  return `'${s.replace(/\\/g, '\\\\').replace(/'/g, "''")}'`;
}

main();
