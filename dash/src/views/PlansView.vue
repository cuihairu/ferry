<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import {
  getPlans, createPlan, updatePlan, deletePlan,
  applyPlan as applyPlanApi,
  type PlanRow, type PlanInput, type PlanApplyResult,
} from '../api'
import { GB, quotaText, formatDate } from '../utils/format'

// Plan management (F-9608): a plan is a sellable package template. Its limit
// fields mirror the user surface (0 = unlimited); applying it to users copies
// the limits over and re-binds plan_id, so the plan-scoped subscription
// delivery (F-1142) follows the switch. Deleting a plan leaves applied users
// plan-less (their stored limits keep working).

const rows = ref<PlanRow[]>([])
const loading = ref(false)

async function load() {
  loading.value = true
  try {
    const res = await getPlans()
    rows.value = res.plans
  } catch (e) {
    ElMessage.error(String(e))
  } finally {
    loading.value = false
  }
}

function cycleText(row: PlanRow): string {
  return row.reset_cycle === 'none' ? '不重置' : { day: '每天', week: '每周', month: '每月' }[row.reset_cycle] ?? row.reset_cycle
}

// ---- Create/edit (one shared form) ----
const dialogVisible = ref(false)
const saving = ref(false)
const editing = ref<PlanRow | null>(null)
const form = reactive({
  name: '',
  note: '',
  enabled: true,
  quotaGb: 0,
  resetCycle: 'none',
  expiresDays: 0,
  bwUp: 0,
  bwDown: 0,
  deviceLimit: 0,
  ipLimit: 0,
})

function openCreate() {
  editing.value = null
  Object.assign(form, { name: '', note: '', enabled: true, quotaGb: 0, resetCycle: 'none', expiresDays: 0, bwUp: 0, bwDown: 0, deviceLimit: 0, ipLimit: 0 })
  dialogVisible.value = true
}

function openEdit(row: PlanRow) {
  editing.value = row
  Object.assign(form, {
    name: row.name,
    note: row.note,
    enabled: row.enabled,
    quotaGb: row.quota_bytes / GB,
    resetCycle: row.reset_cycle,
    expiresDays: row.expires_days,
    bwUp: row.bw_up_mbps,
    bwDown: row.bw_down_mbps,
    deviceLimit: row.device_limit,
    ipLimit: row.ip_limit,
  })
  dialogVisible.value = true
}

function input(): PlanInput {
  return {
    name: form.name.trim(),
    note: form.note.trim(),
    enabled: form.enabled,
    quota_bytes: Math.round(form.quotaGb * GB),
    reset_cycle: form.resetCycle,
    expires_days: form.expiresDays,
    bw_up_mbps: form.bwUp,
    bw_down_mbps: form.bwDown,
    device_limit: form.deviceLimit,
    ip_limit: form.ipLimit,
  }
}

async function save() {
  if (!form.name.trim()) {
    ElMessage.warning('请填写套餐名称')
    return
  }
  saving.value = true
  try {
    if (editing.value) {
      await updatePlan(editing.value.id, input())
      ElMessage.success('已更新')
    } else {
      await createPlan(input())
      ElMessage.success('已创建')
    }
    dialogVisible.value = false
    await load()
  } catch (e) {
    ElMessage.error(String(e))
  } finally {
    saving.value = false
  }
}

async function remove(row: PlanRow) {
  await ElMessageBox.confirm(`删除套餐 ${row.name} 后新用户不可再选；已套用用户保留所存额度且变为无套餐（订阅过滤随之变化），确认？`, '删除套餐', { type: 'warning' })
  try {
    await deletePlan(row.id)
    ElMessage.success('已删除')
    await load()
  } catch (e) {
    ElMessage.error(String(e))
  }
}

// ---- Apply to users (F-1210 upgrade/downgrade flow) ----
const applyVisible = ref(false)
const applySaving = ref(false)
const applyPlan = ref<PlanRow | null>(null)
const applyUsers = ref('')
const applyResults = ref<PlanApplyResult[]>([])

function openApply(row: PlanRow) {
  applyPlan.value = row
  applyUsers.value = ''
  applyResults.value = []
  applyVisible.value = true
}

function parseUserIds(): number[] {
  const ids: number[] = []
  const seen = new Set<number>()
  for (const part of applyUsers.value.split(/[\s,，、]+/)) {
    const n = Number(part)
    if (part && Number.isInteger(n) && n > 0 && !seen.has(n)) {
      seen.add(n)
      ids.push(n)
    }
  }
  return ids
}

async function doApply() {
  if (!applyPlan.value) return
  const ids = parseUserIds()
  if (!ids.length) {
    ElMessage.warning('请输入用户 ID（多个用逗号或空格分隔）')
    return
  }
  applySaving.value = true
  try {
    const res = await applyPlanApi(applyPlan.value.id, ids)
    applyResults.value = res.results
    const failed = res.results.filter((r) => !r.ok).length
    ElMessage.success(`已提交 ${res.applied} 个用户${failed ? `，${failed} 个失败` : ''}`)
    await load()
  } catch (e) {
    ElMessage.error(String(e))
  } finally {
    applySaving.value = false
  }
}

const dialogTitle = computed(() => (editing.value ? `编辑套餐 ${editing.value.name}` : '新建套餐'))

onMounted(load)
</script>

<template>
  <div class="page">
    <h2>套餐</h2>
    <p class="page-desc">可售套餐模板：新建/编辑/删除，或套用到所选用户（拷贝额度与限制并重绑套餐，订阅套餐过滤随之生效）。0 = 不限。</p>

    <div style="margin-bottom: 12px">
      <el-button type="primary" @click="openCreate">新建套餐</el-button>
    </div>

    <el-table :data="rows" v-loading="loading" :header-cell-style="{ background: 'var(--ferry-bg-panel)' }">
      <el-table-column prop="name" label="名称" width="160">
        <template #default="{ row }">
          {{ row.name }}
          <el-tag v-if="!row.enabled" type="info" size="small" style="margin-left: 6px">停用</el-tag>
        </template>
      </el-table-column>
      <el-table-column label="流量" width="110">
        <template #default="{ row }">{{ quotaText(row.quota_bytes) }}</template>
      </el-table-column>
      <el-table-column label="重置周期" width="90">
        <template #default="{ row }">{{ cycleText(row) }}</template>
      </el-table-column>
      <el-table-column label="到期" width="90">
        <template #default="{ row }">{{ row.expires_days > 0 ? `+${row.expires_days}天` : '不变' }}</template>
      </el-table-column>
      <el-table-column label="带宽（上/下 Mbps）" width="140">
        <template #default="{ row }">
          <span v-if="row.bw_up_mbps || row.bw_down_mbps">{{ row.bw_up_mbps || '—' }} / {{ row.bw_down_mbps || '—' }}</span>
          <span v-else>不限</span>
        </template>
      </el-table-column>
      <el-table-column label="设备/IP" width="90">
        <template #default="{ row }">
          <span v-if="row.device_limit || row.ip_limit">{{ row.device_limit || '—' }} / {{ row.ip_limit || '—' }}</span>
          <span v-else>不限</span>
        </template>
      </el-table-column>
      <el-table-column prop="note" label="备注" min-width="140" show-overflow-tooltip />
      <el-table-column label="创建时间" width="150">
        <template #default="{ row }">{{ formatDate(row.created_at) }}</template>
      </el-table-column>
      <el-table-column label="操作" width="210">
        <template #default="{ row }">
          <el-button link type="primary" @click="openApply(row)">套用用户</el-button>
          <el-button link type="primary" @click="openEdit(row)">编辑</el-button>
          <el-button link type="danger" @click="remove(row)">删除</el-button>
        </template>
      </el-table-column>
    </el-table>

    <el-dialog v-model="dialogVisible" :title="dialogTitle" width="520px">
      <el-form label-width="130px">
        <el-form-item label="套餐名称">
          <el-input v-model="form.name" placeholder="如：月付标准套餐" style="width: 300px" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.note" placeholder="选填" style="width: 300px" />
        </el-form-item>
        <el-form-item label="启用">
          <el-switch v-model="form.enabled" />
          <span class="form-hint" style="margin-left: 8px">停用的套餐不可再被套用</span>
        </el-form-item>
        <el-form-item label="流量配额">
          <el-input-number v-model="form.quotaGb" :min="0" :step="10" />
          <span class="form-hint" style="margin-left: 8px">0 = 不限</span>
        </el-form-item>
        <el-form-item label="重置周期">
          <el-select v-model="form.resetCycle" style="width: 160px">
            <el-option label="不重置" value="none" />
            <el-option label="每天" value="day" />
            <el-option label="每周" value="week" />
            <el-option label="每月" value="month" />
          </el-select>
        </el-form-item>
        <el-form-item label="到期天数">
          <el-input-number v-model="form.expiresDays" :min="0" :step="30" />
          <span class="form-hint" style="margin-left: 8px">0 = 不改动用户到期时间</span>
        </el-form-item>
        <el-form-item label="上行带宽">
          <el-input-number v-model="form.bwUp" :min="0" :step="10" />
          <span class="form-hint" style="margin-left: 8px">Mbps，0 = 不限</span>
        </el-form-item>
        <el-form-item label="下行带宽">
          <el-input-number v-model="form.bwDown" :min="0" :step="10" />
          <span class="form-hint" style="margin-left: 8px">Mbps，0 = 不限</span>
        </el-form-item>
        <el-form-item label="设备数上限">
          <el-input-number v-model="form.deviceLimit" :min="0" :step="1" />
          <span class="form-hint" style="margin-left: 8px">0 = 不限</span>
        </el-form-item>
        <el-form-item label="IP 数上限">
          <el-input-number v-model="form.ipLimit" :min="0" :step="1" />
          <span class="form-hint" style="margin-left: 8px">0 = 不限</span>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存</el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="applyVisible" :title="`套用套餐：${applyPlan?.name ?? ''}`" width="560px">
      <el-form>
        <el-form-item label="用户 ID">
          <el-input v-model="applyUsers" type="textarea" :rows="3" placeholder="多个用逗号或空格分隔，如：12, 34 56" style="width: 380px" />
          <span class="form-hint" style="margin-left: 8px">按用户列表页的 ID 填写；套用后这些用户的额度与限制被覆盖，套餐绑定随之改变</span>
        </el-form-item>
      </el-form>
      <div v-if="applyResults.length">
        <h4 style="margin: 8px 0">套用结果</h4>
        <el-table :data="applyResults" size="small" max-height="240" :header-cell-style="{ background: 'var(--ferry-bg-panel)' }">
          <el-table-column prop="user_id" label="用户 ID" width="100" />
          <el-table-column label="结果" min-width="240">
            <template #default="{ row }">
              <el-tag :type="row.ok ? 'success' : 'danger'" size="small">{{ row.ok ? '成功' : '失败' }}</el-tag>
              <span v-if="row.error" style="margin-left: 8px">{{ row.error }}</span>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <template #footer>
        <el-button @click="applyVisible = false">关闭</el-button>
        <el-button type="primary" :loading="applySaving" @click="doApply">套用</el-button>
      </template>
    </el-dialog>
  </div>
</template>
