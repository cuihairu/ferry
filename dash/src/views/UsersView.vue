<script setup lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { get, post, put, del, type User, type UserTemplate, type PlanRow } from '../api'
import { GB, quotaText, formatDate } from '../utils/format'

// P0-15: user table + create/edit dialog + subscription link copy and reset.

const users = ref<User[]>([])
const plans = ref<PlanRow[]>([])
const loading = ref(false)

// Plan names for the table's plan column (F-9608); failures fall back to "#<id>".
const planName = (id: number): string => plans.value.find((p) => p.id === id)?.name ?? `#${id}`

async function load() {
  loading.value = true
  try {
    users.value = await get<User[]>('/api/users')
    const res = await get<{ plans: PlanRow[] }>('/api/plans').catch(() => ({ plans: [] as PlanRow[] }))
    plans.value = res.plans
  } catch (e) {
    ElMessage.error(String(e))
  } finally {
    loading.value = false
  }
}
onMounted(load)

const dialogVisible = ref(false)
const editing = ref<User | null>(null)
const saving = ref(false)
const form = reactive({
  username: '',
  quotaGb: 0,
  resetCycle: 'none',
  expires: null as Date | null,
  enabled: true,
  hadExpiry: false,
  bwUp: 0,
  bwDown: 0,
  deviceLimit: 0,
  ipLimit: 0,
})

// Reset-cycle options (P1-4): none = unlimited; day/week/month recompute usage over calendar windows.
const cycleOptions = [
  { value: 'none', label: '不限' },
  { value: 'day', label: '每日' },
  { value: 'week', label: '每周' },
  { value: 'month', label: '每月' },
]
function cycleLabel(c: string): string {
  return cycleOptions.find((o) => o.value === c)?.label ?? c
}

// G3: the split state column (primary cause of an inactive user). An empty
// status from an older server is treated as active.
function stateLabel(s?: string): string {
  switch (s) {
    case 'expired':
      return '已到期'
    case 'limited':
      return '已超限'
    case 'disabled':
      return '已停用'
    default:
      return '正常'
  }
}
function stateType(s?: string): 'success' | 'warning' | 'info' | 'danger' {
  switch (s) {
    case 'expired':
      return 'danger'
    case 'limited':
      return 'warning'
    case 'disabled':
      return 'info'
    default:
      return 'success'
  }
}

function openCreate() {
  editing.value = null
  Object.assign(form, { username: '', quotaGb: 0, resetCycle: 'none', expires: null, enabled: true, hadExpiry: false, bwUp: 0, bwDown: 0, deviceLimit: 0, ipLimit: 0 })
  dialogVisible.value = true
}

function openEdit(u: User) {
  editing.value = u
  Object.assign(form, {
    username: u.username,
    quotaGb: u.quota_bytes / GB,
    resetCycle: u.reset_cycle || 'none',
    expires: u.expires_at ? new Date(u.expires_at) : null,
    enabled: u.enabled,
    hadExpiry: !!u.expires_at,
    bwUp: u.bw_up_mbps,
    bwDown: u.bw_down_mbps,
    deviceLimit: u.device_limit,
    ipLimit: u.ip_limit,
  })
  dialogVisible.value = true
}

// Apply the default template (P1-5): fill the settings' default quota/duration/cycle/bandwidth limits into the form, still editable.
async function applyTemplate() {
  try {
    const t = await get<UserTemplate>('/api/user-template')
    form.quotaGb = t.quota_bytes / GB
    form.resetCycle = t.reset_cycle || 'none'
    form.expires = t.expire_days > 0 ? new Date(Date.now() + t.expire_days * 86400000) : null
    form.bwUp = t.bw_up_mbps
    form.bwDown = t.bw_down_mbps
    ElMessage.success('已套用默认模板')
  } catch (e) {
    ElMessage.error(String(e))
  }
}

async function save() {
  const username = form.username.trim()
  if (!username) {
    ElMessage.warning('请输入用户名')
    return
  }
  saving.value = true
  try {
    // The backend applies PATCH semantics to expires_at: passing null does not clear it; clearing requires an explicit clear_expire.
    const body: Record<string, unknown> = {
      username,
      quota_bytes: Math.round(form.quotaGb * GB),
      reset_cycle: form.resetCycle,
      enabled: form.enabled,
      bw_up_mbps: form.bwUp,
      bw_down_mbps: form.bwDown,
      device_limit: form.deviceLimit,
      ip_limit: form.ipLimit,
    }
    if (form.expires) {
      body.expires_at = form.expires.toISOString()
    } else if (editing.value && form.hadExpiry) {
      body.clear_expire = true
    }
    if (editing.value) {
      await put(`/api/users/${editing.value.id}`, body)
    } else {
      await post('/api/users', body)
    }
    dialogVisible.value = false
    ElMessage.success('已保存')
    await load()
  } catch (e) {
    ElMessage.error(String(e))
  } finally {
    saving.value = false
  }
}

function subUrl(u: User): string {
  return `${location.origin}/sub/${u.sub_token}`
}

// Bandwidth limit display: 0 = unlimited (P2-3).
function bwText(u: User): string {
  if (!u.bw_up_mbps && !u.bw_down_mbps) return '不限'
  const parts: string[] = []
  parts.push(u.bw_up_mbps ? `↑${u.bw_up_mbps}` : '↑—')
  parts.push(u.bw_down_mbps ? `↓${u.bw_down_mbps}` : '↓—')
  return parts.join(' ')
}

async function copyLink(u: User) {
  await navigator.clipboard.writeText(subUrl(u))
  ElMessage.success('订阅链接已复制')
}

async function resetToken(u: User) {
  await ElMessageBox.confirm('旧订阅链接将立即失效，确认重置？', '重置订阅令牌', { type: 'warning' })
  await post(`/api/users/${u.id}/sub-token`)
  ElMessage.success('已重置')
  await load()
}

async function toggleEnabled(u: User, enabled: boolean) {
  try {
    await put(`/api/users/${u.id}`, { enabled })
    u.enabled = enabled
  } catch (e) {
    ElMessage.error(String(e))
  }
}

async function remove(u: User) {
  await ElMessageBox.confirm(`删除用户 ${u.username} 将连带删除其流量记录，确认？`, '删除用户', { type: 'warning' })
  // F-1709: the server demands the username as a second confirmation.
  await del(`/api/users/${u.id}`, { confirm: u.username })
  ElMessage.success('已删除')
  await load()
}

// User migration (import/export): export a full JSON backup; import parses the file and creates accounts in
// batch, reporting created/skipped on success, with a dialog listing skip reasons (capped at 20 rows).
async function doExport() {
  try {
    const data = await get<{ users: User[]; count: number }>('/api/users/export')
    const blob = new Blob([JSON.stringify(data, null, 2)], { type: 'application/json' })
    const a = document.createElement('a')
    a.href = URL.createObjectURL(blob)
    a.download = `ferry-users-${new Date().toISOString().slice(0, 10)}.json`
    a.click()
    URL.revokeObjectURL(a.href)
  } catch (e) {
    ElMessage.error(String(e))
  }
}

const importing = ref(false)
const importInput = ref<HTMLInputElement>()

async function onImportFile(ev: Event) {
  const file = (ev.target as HTMLInputElement).files?.[0]
  ;(ev.target as HTMLInputElement).value = ''
  if (!file) return
  let parsed: unknown
  try {
    parsed = JSON.parse(await file.text())
  } catch {
    ElMessage.error('文件不是合法 JSON')
    return
  }
  const rows = Array.isArray(parsed) ? parsed : (parsed as { users?: unknown[] })?.users
  if (!Array.isArray(rows) || rows.length === 0) {
    ElMessage.error('文件里没有用户行')
    return
  }
  importing.value = true
  try {
    const out = await post<{ created: number; skipped: number; skipped_rows: { username: string; reason: string }[] }>('/api/users/import', { users: rows })
    ElMessage.success(`导入完成：新建 ${out.created}，跳过 ${out.skipped}`)
    if (out.skipped_rows?.length) {
      const lines = out.skipped_rows.slice(0, 20).map((r) => `${r.username}：${r.reason}`)
      if (out.skipped_rows.length > 20) lines.push(`… 共 ${out.skipped_rows.length} 行`)
      ElMessageBox.alert(lines.join('\n'), '跳过明细', { customStyle: { whiteSpace: 'pre-wrap' } })
    }
    await load()
  } catch (e) {
    ElMessage.error(String(e))
  } finally {
    importing.value = false
  }
}
</script>

<template>
  <div class="page">
    <h2>用户</h2>
    <p class="page-desc">订阅用户与配额管理。</p>

    <div class="toolbar">
      <el-button type="primary" @click="openCreate">新建用户</el-button>
      <el-button @click="doExport">导出</el-button>
      <el-button :loading="importing" @click="importInput?.click()">导入</el-button>
      <input ref="importInput" type="file" accept=".json,application/json" style="display: none" @change="onImportFile" />
    </div>

    <el-table :data="users" v-loading="loading" :header-cell-style="{ background: 'var(--ferry-bg-panel)' }">
      <el-table-column prop="username" label="用户名" min-width="140" />
      <el-table-column label="在线" width="90">
        <template #default="{ row }">
          <el-tag v-if="row.online" type="success" size="small" effect="plain">在线</el-tag>
          <el-tag v-else type="info" size="small" effect="plain">离线</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="最近接入" width="160">
        <template #default="{ row }">
          <span v-if="row.last_node">{{ row.last_node }}</span>
          <span v-else>—</span>
        </template>
      </el-table-column>
      <el-table-column label="配额" width="110">
        <template #default="{ row }">{{ quotaText(row.quota_bytes) }}</template>
      </el-table-column>
      <el-table-column label="套餐" width="120">
        <template #default="{ row }">
          <span v-if="row.plan_id">{{ planName(row.plan_id) }}</span>
          <span v-else style="color: var(--ferry-text-subtle)">—</span>
        </template>
      </el-table-column>
      <el-table-column label="带宽" width="110">
        <template #default="{ row }">{{ bwText(row) }}</template>
      </el-table-column>
      <el-table-column label="重置" width="80">
        <template #default="{ row }">{{ cycleLabel(row.reset_cycle) }}</template>
      </el-table-column>
      <el-table-column label="到期" width="150">
        <template #default="{ row }">{{ formatDate(row.expires_at) }}</template>
      </el-table-column>
      <el-table-column label="状态" width="100">
        <template #default="{ row }">
          <!-- G3: show the primary cause of an inactive user separately from the date. -->
          <el-tag :type="stateType(row.status)" size="small" effect="plain">{{ stateLabel(row.status) }}</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="启用" width="80">
        <template #default="{ row }">
          <el-switch :model-value="row.enabled" @change="(v: boolean) => toggleEnabled(row, v)" />
        </template>
      </el-table-column>
      <el-table-column label="订阅链接" min-width="160">
        <template #default="{ row }">
          <el-button link type="primary" @click="copyLink(row)">复制链接</el-button>
        </template>
      </el-table-column>
      <el-table-column label="创建时间" width="150">
        <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="200" fixed="right">
        <template #default="{ row }">
          <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
          <el-button link @click="resetToken(row)">重置令牌</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialogVisible" :title="editing ? '编辑用户' : '新建用户'" width="480px">
      <el-form label-width="90px">
        <el-form-item v-if="!editing">
          <el-button size="small" @click="applyTemplate">套用默认模板</el-button>
        </el-form-item>
        <el-form-item label="用户名">
          <el-input v-model="form.username" maxlength="64" placeholder="1-64 字符" />
        </el-form-item>
        <el-form-item label="配额 (GiB)">
          <el-input-number v-model="form.quotaGb" :min="0" :step="10" />
          <span class="form-hint">0 表示不限</span>
        </el-form-item>
        <el-form-item label="带宽限额">
          <div class="bw-row">
            <el-input-number v-model="form.bwUp" :min="0" :max="100000" :step="10" />
            <span class="bw-sep">↑ Mbps</span>
            <el-input-number v-model="form.bwDown" :min="0" :max="100000" :step="10" />
            <span class="bw-sep">↓ Mbps</span>
          </div>
          <span class="form-hint">0 表示不限（P2-3，节点侧执行）</span>
        </el-form-item>
        <el-form-item label="设备数上限">
          <el-input-number v-model="form.deviceLimit" :min="0" :max="1000" :step="1" />
          <span class="form-hint">0 表示不限（P2-4，按订阅端 X-Client-Hwid 计，客户端需上报）</span>
        </el-form-item>
        <el-form-item label="IP 数上限">
          <el-input-number v-model="form.ipLimit" :min="0" :max="1000" :step="1" />
          <span class="form-hint">0 表示不限（P2-4，24h 窗口内独立 IP 数，超限拒访）</span>
        </el-form-item>
        <el-form-item label="重置周期">
          <el-select v-model="form.resetCycle" style="width: 160px">
            <el-option v-for="o in cycleOptions" :key="o.value" :label="o.label" :value="o.value" />
          </el-select>
          <span class="form-hint">用量按该周期重新计算</span>
        </el-form-item>
        <el-form-item label="到期时间">
          <el-date-picker v-model="form.expires" type="datetime" placeholder="留空表示不限期" style="width: 100%" />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>
  </div>
</template>

<style scoped>
.toolbar {
  margin-bottom: 16px;
}
.form-hint {
  margin-left: 10px;
  color: var(--ferry-text-muted);
  font-size: 12px;
}
.bw-row {
  display: flex;
  align-items: center;
  gap: 8px;
}
.bw-sep {
  color: var(--ferry-text-muted);
  font-size: 12px;
}
</style>
