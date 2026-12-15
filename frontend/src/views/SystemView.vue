<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useSystemStore } from '@/stores/system'
import { apiRequest, apiFetchRaw, apiURL } from '@/services/api'
import { useUiPreferences } from '@/composables/useUiPreferences'
import { confirmAction } from '@/composables/useConfirm'
import { isEncryptedBackupFilename, validateBackupPassphrase } from '@/utils/r3p'

const { t } = useUiPreferences()

interface SystemVersionInfo {
  version: string
  revision: number
  released_at: string
  repo_url: string
  branch: string
  commit_sha: string
  changelog: string
}

interface StagedFirmwareInfo {
  present: boolean
  filename: string
  path: string
  size_bytes: number
  sha256: string
  format_type: string
  valid: boolean
  check_msg: string
  uploaded_at: string
}

interface GitHubCheckResult {
  reachable: boolean
  repo_url: string
  owner: string
  repo: string
  branch: string
  current_version: string
  current_revision: number
  remote_version: string
  remote_revision: number
  update_available: boolean
  released_at: string
  commit_sha: string
  commit_message: string
  commit_date: string
  changelog: string
  bundle_url: string
  sysupgrade_url: string
  message: string
  logs: string[]
}

const system = useSystemStore()
const logs = ref<string[]>([])
const logFilter = ref('')
const loadingLogs = ref(false)
const rebootConfirm = ref(false)
const rebooting = ref(false)
const notice = ref<string | null>(null)
const errorMsg = ref<string | null>(null)

const editHostname = ref('R3P-Router')
const editTimezone = ref('ICT-7')
const savingSettings = ref(false)
const downloadingBackup = ref(false)
const downloadingEncrypted = ref(false)
const backupPassphrase = ref('')
const backupPassphraseConfirm = ref('')

// Firmware & GitHub Update State
const currentVer = ref<SystemVersionInfo>({
  version: '—',
  revision: 0,
  released_at: '—',
  repo_url: 'https://github.com/neopro90/R3P_Project.git',
  branch: 'main',
  commit_sha: '',
  changelog: '',
})

interface SettingsDBSummary {
  path: string
  engine: string
  initialized: boolean
  size_bytes: number
  schema_version: number
  migrated_at?: string
  last_migration_count: number
  buckets: Record<string, number>
  total_keys: number
}

const dbSummary = ref<SettingsDBSummary | null>(null)
const syncingDb = ref(false)
const stagedFw = ref<StagedFirmwareInfo>({
  present: false,
  filename: '',
  path: '',
  size_bytes: 0,
  sha256: '',
  format_type: '',
  valid: false,
  check_msg: '',
  uploaded_at: '',
})
const fwLogs = ref<string[]>([])
const ghCheck = ref<GitHubCheckResult | null>(null)

const checkingGh = ref(false)
const updatingFromGh = ref(false)
const uploadingFw = ref(false)
const applyingFw = ref(false)
const keepSettings = ref(true)
const forceFlash = ref(false)
const selectedFwFile = ref<File | null>(null)

const filteredLogs = computed(() => {
  const q = logFilter.value.trim().toLowerCase()
  if (!q) return logs.value
  return logs.value.filter((l) => l.toLowerCase().includes(q))
})

async function fetchFirmwareStatus() {
  try {
    const res = await apiRequest<{
      current: SystemVersionInfo
      staged: StagedFirmwareInfo
      logs: string[]
    }>('/system/firmware/status')
    if (res?.current) currentVer.value = res.current
    if (res?.staged) stagedFw.value = res.staged
    if (res?.logs) fwLogs.value = res.logs
  } catch (err: any) {
    errorMsg.value = 'Lỗi đọc trạng thái Firmware: ' + (err?.message || err)
  }
}

async function saveGitHubRepoConfig() {
  errorMsg.value = null
  try {
    const res = await apiRequest<{ current: SystemVersionInfo; message: string }>('/system/firmware/config', {
      method: 'PUT',
      body: JSON.stringify({
        repo_url: currentVer.value.repo_url.trim(),
        branch: currentVer.value.branch.trim() || 'main',
      }),
    })
    if (res.current) currentVer.value = res.current
    notice.value = res.message || 'Đã lưu cấu hình URL GitHub cập nhật!'
  } catch (err: any) {
    errorMsg.value = 'Lỗi lưu cấu hình GitHub: ' + (err?.message || err)
  }
}

async function checkUpdateFromGitHub() {
  checkingGh.value = true
  errorMsg.value = null
  notice.value = null
  try {
    await saveGitHubRepoConfig()
    const params = new URLSearchParams({
      repo_url: currentVer.value.repo_url.trim(),
      branch: currentVer.value.branch.trim() || 'main',
    })
    const res = await apiRequest<GitHubCheckResult>(`/system/firmware/github-check?${params.toString()}`)
    ghCheck.value = res
    if (res.logs) fwLogs.value = res.logs
    notice.value = res.message
  } catch (err: any) {
    errorMsg.value = 'Lỗi kiểm tra cập nhật GitHub: ' + (err?.message || err)
  } finally {
    checkingGh.value = false
  }
}

async function triggerGitHubUpdate(mode: 'os_bundle' | 'sysupgrade') {
  const confirmed = await confirmAction({
    title: mode === 'sysupgrade' ? 'Tải firmware từ GitHub' : 'Cập nhật R3P OS từ GitHub',
    message: mode === 'sysupgrade'
      ? 'Hệ thống sẽ tải firmware sysupgrade từ GitHub và chuẩn bị cập nhật. Hãy chắc chắn nguồn phát hành đáng tin cậy.\n\nTiếp tục?'
      : 'Hệ thống sẽ tải và cài gói cập nhật R3P OS từ GitHub. Quá trình có thể làm gián đoạn dịch vụ và khởi động lại router.\n\nTiếp tục?',
    confirmLabel: mode === 'sysupgrade' ? 'Tải firmware' : 'Cập nhật ngay',
    danger: true,
  })
  if (!confirmed) return
  updatingFromGh.value = true
  errorMsg.value = null
  notice.value = mode === 'os_bundle'
    ? 'Đang tải và cập nhật trực tuyến R3P OS Bundle từ GitHub...'
    : 'Đang tải Firmware Sysupgrade (.bin) từ GitHub...'
  try {
    const res = await apiRequest<{
      current?: SystemVersionInfo
      version?: SystemVersionInfo
      staged?: StagedFirmwareInfo
      logs?: string[]
      message: string
    }>('/system/firmware/github-update', {
      method: 'POST',
      body: JSON.stringify({
        repo_url: currentVer.value.repo_url.trim(),
        branch: currentVer.value.branch.trim() || 'main',
        mode,
        keep_settings: keepSettings.value,
      }),
    })
    if (res.current) currentVer.value = res.current
    else if (res.version) currentVer.value = res.version
    if (res.staged) {
      stagedFw.value = res.staged
      forceFlash.value = false
    }
    if (res.logs) fwLogs.value = res.logs
    notice.value = res.message
    await fetchFirmwareStatus()
  } catch (err: any) {
    errorMsg.value = 'Lỗi cập nhật từ GitHub: ' + (err?.message || err)
  } finally {
    updatingFromGh.value = false
  }
}

function onFileSelected(ev: Event) {
  const input = ev.target as HTMLInputElement
  if (input.files && input.files.length > 0) {
    selectedFwFile.value = input.files[0] ?? null
  }
}

async function uploadManualFirmware() {
  if (!selectedFwFile.value) return
  uploadingFw.value = true
  errorMsg.value = null
  forceFlash.value = false
  notice.value = `Đang tải file '${selectedFwFile.value.name}' lên bộ nhớ RAM (/tmp) của Router...`
  try {
    const formData = new FormData()
    formData.append('file', selectedFwFile.value)
    const data = await apiRequest<{
      staged?: StagedFirmwareInfo
      logs?: string[]
      message?: string
    }>('/system/firmware/upload', {
      method: 'POST',
      body: formData,
    })
    if (data?.staged) stagedFw.value = data.staged
    if (data?.logs) fwLogs.value = data.logs
    notice.value = data?.message || 'Tải lên và kiểm tra file Firmware thành công!'
  } catch (err: any) {
    errorMsg.value = 'Lỗi tải lên Firmware: ' + (err?.message || err)
  } finally {
    uploadingFw.value = false
  }
}

async function applyStagedFirmware() {
  if (!stagedFw.value.valid && !forceFlash.value) {
    errorMsg.value = 'File Firmware chưa vượt qua kiểm tra hợp lệ. Vui lòng tích xác nhận Force Flash nếu thực sự muốn tiếp tục.'
    return
  }
  const confirmed = await confirmAction({
    title: 'Flash firmware lên router',
    message: `${stagedFw.value.valid ? 'Firmware đã vượt qua kiểm tra.' : 'CẢNH BÁO: Firmware chưa vượt qua kiểm tra hợp lệ chuẩn (Force Flash)!'}\n\nThiết bị sẽ khởi động lại. Không tắt nguồn trong quá trình nạp firmware. Thao tác sai có thể làm router không khởi động được.\n\nTiếp tục Flash?`,
    confirmLabel: 'Flash ngay',
    danger: true,
  })
  if (!confirmed) return
  applyingFw.value = true
  errorMsg.value = null
  notice.value = 'Đang thực thi cập nhật Firmware / OS... Vui lòng chờ hệ thống khởi động lại dịch vụ!'
  try {
    const res = await apiRequest<{
      mode: string
      logs: string[]
      message: string
    }>('/system/firmware/apply', {
      method: 'POST',
      body: JSON.stringify({
        keep_settings: keepSettings.value,
        force: forceFlash.value,
      }),
    })
    if (res.logs) fwLogs.value = res.logs
    notice.value = res.message
    await fetchFirmwareStatus()
  } catch (err: any) {
    errorMsg.value = 'Lỗi áp dụng bản cập nhật: ' + (err?.message || err)
  } finally {
    applyingFw.value = false
  }
}

async function fetchLogs() {
  loadingLogs.value = true
  try {
    const res = await apiRequest<{ lines: string[] }>('/logs')
    if (res?.lines) logs.value = res.lines.slice().reverse()
  } catch (err: any) {
    errorMsg.value = 'Log read error: ' + (err?.message || err)
  } finally {
    loadingLogs.value = false
  }
}

const clearingLogs = ref(false)
async function clearAllLogs() {
  const confirmed = await confirmAction({
    title: 'Xóa nhật ký hệ thống',
    message: 'Xóa sạch toàn bộ bộ đệm nhật ký hệ thống (logread & dmesg)? Thao tác này không thể hoàn tác.',
    confirmLabel: 'Xóa log',
    danger: true,
  })
  if (!confirmed) return
  clearingLogs.value = true
  try {
    await apiRequest('/logs', { method: 'DELETE' })
    notice.value = 'Đã xóa sạch bộ đệm nhật ký hệ thống thành công!'
    logs.value = []
    setTimeout(() => { notice.value = null }, 3000)
  } catch (err: any) {
    errorMsg.value = 'Lỗi xóa log: ' + (err?.message || err)
  } finally {
    clearingLogs.value = false
  }
}

async function saveSystemSettings() {
  savingSettings.value = true
  try {
    await apiRequest('/system/settings', {
      method: 'PUT',
      body: JSON.stringify({
        hostname: editHostname.value.trim(),
        timezone: editTimezone.value.trim(),
      }),
    })
    await system.refresh()
    notice.value = `System hostname updated to '${editHostname.value}'!`
    setTimeout(() => { notice.value = null }, 3000)
  } catch (err: any) {
    errorMsg.value = 'Settings error: ' + (err?.message || err)
  } finally {
    savingSettings.value = false
  }
}

async function flushRam() {
  try {
    await apiRequest('/system/drop-caches', { method: 'POST' })
    await system.refresh()
    notice.value = 'Kernel pagecache, dentries and inodes flushed!'
    setTimeout(() => { notice.value = null }, 3000)
  } catch (err: any) {
    errorMsg.value = 'Error: ' + (err?.message || err)
  }
}

async function triggerReboot() {
  rebooting.value = true
  notice.value = 'Router is rebooting now… Please wait ~45 seconds to reconnect.'
  try {
    await apiRequest('/system/reboot', { method: 'POST' })
  } catch {
    // Expected connection drop during reboot
  }
}

// ─── Config Backup & Restore ────────────────────────────────────────────────
const restoringConfig = ref(false)
const restoreFileInput = ref<HTMLInputElement | null>(null)
const restoreModalOpen = ref(false)
const selectedRestoreFile = ref<File | null>(null)
const restoreReboot = ref(true)
const restorePassphrase = ref('')

function openRestorePicker() {
  restoreFileInput.value?.click()
}

function handleRestoreFileChange(e: Event) {
  const target = e.target as HTMLInputElement
  if (target.files && target.files.length > 0) {
    selectedRestoreFile.value = target.files[0]
    restorePassphrase.value = ''
    restoreModalOpen.value = true
  }
}

async function executeRestore() {
  if (!selectedRestoreFile.value) return
  if (isEncryptedBackupFilename(selectedRestoreFile.value.name) && !restorePassphrase.value.trim()) {
    errorMsg.value = 'Vui lòng nhập mật khẩu giải mã cho tệp .r3pbak.'
    return
  }
  restoringConfig.value = true
  notice.value = `Đang tải file '${selectedRestoreFile.value.name}' và khôi phục cấu hình hệ thống...`
  errorMsg.value = null

  try {
    const formData = new FormData()
    formData.append('file', selectedRestoreFile.value)
    formData.append('reboot', restoreReboot.value ? 'true' : 'false')
    if (restorePassphrase.value.trim()) {
      formData.append('passphrase', restorePassphrase.value)
    }

    const resp = await apiFetchRaw('/system/restore', {
      method: 'POST',
      body: formData,
    })

    const payload = await resp.json()
    if (!resp.ok || !payload.ok) {
      throw new Error(payload.error || payload.data || `HTTP ${resp.status}`)
    }

    restoreModalOpen.value = false
    selectedRestoreFile.value = null
    restorePassphrase.value = ''
    if (restoreFileInput.value) restoreFileInput.value.value = ''

    if (payload.data?.reboot) {
      rebooting.value = true
      notice.value = payload.data?.message || 'Khôi phục thành công! Router đang khởi động lại...'
    } else {
      notice.value = payload.data?.message || 'Khôi phục cấu hình thành công!'
      setTimeout(() => { notice.value = null }, 5000)
      await system.refresh()
    }
  } catch (err: any) {
    errorMsg.value = 'Lỗi khôi phục cấu hình: ' + (err?.message || err)
  } finally {
    restoringConfig.value = false
  }
}

async function downloadBackup() {
  downloadingBackup.value = true
  errorMsg.value = null
  try {
    const resp = await apiFetchRaw('/system/backup')
    if (!resp.ok) {
      let msg = `HTTP ${resp.status}`
      try {
        const j = await resp.json()
        if (j?.error) msg = j.error
      } catch {}
      throw new Error(msg)
    }
    const blob = await resp.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'r3p-backup.tar.gz'
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    notice.value = 'Đã tải bản sao lưu cấu hình an toàn (đã lọc bí mật)!'
    setTimeout(() => { notice.value = null }, 4000)
  } catch (err: any) {
    errorMsg.value = 'Lỗi tải bản sao lưu: ' + (err?.message || err)
  } finally {
    downloadingBackup.value = false
  }
}

async function downloadEncryptedBackup() {
  const pass = backupPassphrase.value
  const passError = validateBackupPassphrase(pass)
  if (passError) {
    errorMsg.value = passError
    return
  }
  if (pass !== backupPassphraseConfirm.value) {
    errorMsg.value = 'Mật khẩu xác nhận không khớp.'
    return
  }
  const confirmed = await confirmAction({
    title: 'Sao lưu đầy đủ (mã hoá)',
    message: 'Bản sao lưu này chứa TOÀN BỘ bí mật của router: mật khẩu root, khóa API, TLS key, cấu hình Wi-Fi/PPPoE, token Telegram và Google Drive.\n\nHãy lưu trữ cẩn thận và không chia sẻ công khai. Tiếp tục tải?',
    confirmLabel: 'Tải bản sao lưu',
    danger: true,
  })
  if (!confirmed) return
  downloadingEncrypted.value = true
  errorMsg.value = null
  try {
    const resp = await fetch(apiURL('/system/backup'), {
      method: 'POST',
      credentials: 'include',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/octet-stream',
      },
      body: JSON.stringify({ passphrase: pass }),
    })
    if (!resp.ok) {
      let message = `HTTP ${resp.status}`
      try {
        const payload = await resp.json()
        message = payload?.error || payload?.message || message
      } catch {
        // keep HTTP status
      }
      throw new Error(message)
    }
    const blob = await resp.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `r3p-backup-full-${new Date().toISOString().slice(0, 10)}.r3pbak`
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
    backupPassphrase.value = ''
    backupPassphraseConfirm.value = ''
    notice.value = 'Đã tạo bản sao lưu đầy đủ có mã hoá (.r3pbak)!'
    setTimeout(() => { notice.value = null }, 5000)
  } catch (err: any) {
    errorMsg.value = 'Lỗi tạo bản sao lưu đầy đủ: ' + (err?.message || err)
  } finally {
    downloadingEncrypted.value = false
  }
}

async function fetchDbSummary() {
  try {
    const res = await apiRequest<SettingsDBSummary>('/system/db')
    if (res) dbSummary.value = res
  } catch (err: any) {
    errorMsg.value = 'Không đọc được thông tin CSDL: ' + (err?.message || err)
  }
}

async function syncSettingsDatabase() {
  syncingDb.value = true
  errorMsg.value = null
  try {
    const res = await apiRequest<{ migrated: number; summary: SettingsDBSummary }>('/system/db', {
      method: 'POST',
      body: JSON.stringify({ action: 'migrate' }),
    })
    if (res?.summary) dbSummary.value = res.summary
    notice.value = `Đã đồng bộ Settings DB (${res?.summary?.total_keys ?? 0} cấu hình trong r3p.db, nhập mới ${res?.migrated ?? 0})!`
    setTimeout(() => { notice.value = null }, 3500)
  } catch (err: any) {
    errorMsg.value = 'Lỗi đồng bộ Settings DB: ' + (err?.message || err)
  } finally {
    syncingDb.value = false
  }
}

interface AutoBackupConfig {
  enabled: boolean
  schedule: string
  backup_type: 'full' | 'config' | 'db'
  target_dir: string
  retention_days: number
  encrypt: boolean
  passphrase: string
  last_run?: string
  last_status?: string
  last_file?: string
  last_output?: string
}

interface BackupFileItem {
  name: string
  path: string
  size_bytes: number
  mod_time: string
  type: string
}

const dbActiveTab = ref<'overview' | 'autobackup'>('overview')
const autoBackupConfig = ref<AutoBackupConfig>({
  enabled: false,
  schedule: '0 2 * * *',
  backup_type: 'full',
  target_dir: '/mnt/sda1/backups',
  retention_days: 14,
  encrypt: false,
  passphrase: '',
})
const existingBackups = ref<BackupFileItem[]>([])
const loadingAutoBackup = ref(false)
const savingAutoBackup = ref(false)
const runningAutoBackup = ref(false)
const deletingBackupFile = ref<string | null>(null)
const customScheduleInput = ref('')
const selectedSchedulePreset = ref('0 2 * * *')

function onSchedulePresetChange() {
  if (selectedSchedulePreset.value !== 'custom') {
    autoBackupConfig.value.schedule = selectedSchedulePreset.value
  } else if (customScheduleInput.value) {
    autoBackupConfig.value.schedule = customScheduleInput.value
  }
}

function onCustomScheduleInput() {
  if (selectedSchedulePreset.value === 'custom') {
    autoBackupConfig.value.schedule = customScheduleInput.value.trim()
  }
}

async function fetchAutoBackup() {
  loadingAutoBackup.value = true
  try {
    const res = await apiRequest<{ config: AutoBackupConfig; backups: BackupFileItem[] }>('/system/autobackup')
    if (res?.config) {
      autoBackupConfig.value = {
        ...autoBackupConfig.value,
        ...res.config,
        encrypt: Boolean(res.config.encrypt),
        passphrase: res.config.passphrase || '',
      }
      if (['0 2 * * *', '0 3 * * *', '0 4 * * *', '0 */12 * * *', '0 2 * * 0'].includes(res.config.schedule)) {
        selectedSchedulePreset.value = res.config.schedule
      } else {
        selectedSchedulePreset.value = 'custom'
        customScheduleInput.value = res.config.schedule
      }
    }
    if (res?.backups) {
      existingBackups.value = res.backups
    }
  } catch (err: any) {
    errorMsg.value = 'Không tải được cấu hình sao lưu tự động: ' + (err?.message || err)
  } finally {
    loadingAutoBackup.value = false
  }
}

async function saveAutoBackup() {
  if (autoBackupConfig.value.encrypt) {
    const pass = autoBackupConfig.value.passphrase.trim()
    const masked = /[•*]/.test(pass)
    if (!pass) {
      errorMsg.value = 'Vui lòng nhập mật khẩu mã hoá cho bản sao lưu tự động.'
      return
    }
    if (!masked) {
      const passError = validateBackupPassphrase(pass)
      if (passError) {
        errorMsg.value = passError
        return
      }
    }
  }
  savingAutoBackup.value = true
  errorMsg.value = null
  try {
    if (selectedSchedulePreset.value === 'custom' && customScheduleInput.value) {
      autoBackupConfig.value.schedule = customScheduleInput.value.trim()
    }
    const res = await apiRequest<{ message: string; config: AutoBackupConfig; backups: BackupFileItem[] }>('/system/autobackup', {
      method: 'POST',
      body: JSON.stringify(autoBackupConfig.value),
    })
    if (res?.config) {
      autoBackupConfig.value = {
        ...autoBackupConfig.value,
        ...res.config,
        encrypt: Boolean(res.config.encrypt),
        passphrase: res.config.passphrase || '',
      }
    }
    if (res?.backups) existingBackups.value = res.backups
    notice.value = res?.message || 'Đã lưu cài đặt tự động sao lưu và đồng bộ sang /etc/crontabs/root!'
    setTimeout(() => { notice.value = null }, 4000)
  } catch (err: any) {
    errorMsg.value = 'Lỗi lưu tự động sao lưu: ' + (err?.message || err)
  } finally {
    savingAutoBackup.value = false
  }
}

async function runAutoBackupNow() {
  runningAutoBackup.value = true
  errorMsg.value = null
  try {
    const res = await apiRequest<{ message: string; created_file: string; config: AutoBackupConfig; backups: BackupFileItem[] }>('/system/autobackup/run', {
      method: 'POST',
    })
    if (res?.config) {
      autoBackupConfig.value = {
        ...autoBackupConfig.value,
        ...res.config,
        encrypt: Boolean(res.config.encrypt),
        passphrase: res.config.passphrase || '',
      }
    }
    if (res?.backups) existingBackups.value = res.backups
    notice.value = res?.message || `Đã tạo bản sao lưu ${res?.created_file || ''} thành công!`
    setTimeout(() => { notice.value = null }, 4500)
  } catch (err: any) {
    errorMsg.value = 'Lỗi khi chạy sao lưu ngay: ' + (err?.message || err)
  } finally {
    runningAutoBackup.value = false
  }
}

async function downloadBackupItem(file: BackupFileItem) {
  try {
    const resp = await apiFetchRaw(`/system/autobackup/file?file=${encodeURIComponent(file.name)}`)
    if (!resp.ok) throw new Error('HTTP ' + resp.status)
    const blob = await resp.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = file.name
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 1000)
  } catch (err: any) {
    errorMsg.value = 'Lỗi tải bản sao lưu: ' + (err?.message || err)
  }
}

async function deleteBackupItem(file: BackupFileItem) {
  const confirmed = await confirmAction({
    title: 'Xóa bản sao lưu',
    message: `Bạn có chắc chắn muốn xóa bản sao lưu "${file.name}"? Thao tác này không thể hoàn tác.`,
    confirmLabel: 'Xóa',
    danger: true,
  })
  if (!confirmed) return
  deletingBackupFile.value = file.name
  try {
    const res = await apiRequest<{ message: string; backups: BackupFileItem[] }>(`/system/autobackup/file?file=${encodeURIComponent(file.name)}`, {
      method: 'DELETE',
    })
    if (res?.backups) existingBackups.value = res.backups
    notice.value = res?.message || `Đã xóa ${file.name} thành công!`
    setTimeout(() => { notice.value = null }, 3500)
  } catch (err: any) {
    errorMsg.value = 'Lỗi xóa bản sao lưu: ' + (err?.message || err)
  } finally {
    deletingBackupFile.value = null
  }
}

onMounted(async () => {
  await system.refresh()
  if (system.hostname && system.hostname !== '—') {
    editHostname.value = system.hostname
  }
  if (system.timezone) {
    editTimezone.value = system.timezone
  }
  await Promise.all([fetchFirmwareStatus(), fetchLogs(), fetchDbSummary(), fetchAutoBackup()])
})
</script>

<template>
  <div class="view-shell h-full overflow-y-auto p-3 space-y-3">
    <!-- Floating Toast Notifications (Never shift layout) -->
    <div v-if="errorMsg" class="r3p-toast r3p-toast-error" role="status" aria-live="polite">
      <div class="flex items-start justify-between gap-3">
        <span class="r3p-toast-text">{{ errorMsg }}</span>
        <button type="button" class="text-rose-300 hover:text-white shrink-0 font-bold" @click="errorMsg = null">✕</button>
      </div>
    </div>
    <div v-else-if="notice" class="r3p-toast r3p-toast-success" role="status" aria-live="polite">
      <div class="flex items-start justify-between gap-3">
        <span class="r3p-toast-text">{{ notice }}</span>
        <button type="button" class="text-emerald-300 hover:text-white shrink-0 font-bold" @click="notice = null">✕</button>
      </div>
    </div>

    <!-- 1. FIRMWARE UPDATE CENTER (ONLINE VIA GITHUB URL & MANUAL UPLOAD) -->
    <div class="pro-card border border-sky-500/30">
      <div class="pro-card-header flex-wrap gap-2">
        <div class="min-w-0">
          <span class="pro-card-title text-sky-400">{{ t('sys_ota_heading') }}</span>
          <p class="text-[11px] text-gray-400 mt-0.5 truncate">
            {{ t('sys_current_ver') }} <strong class="mono text-emerald-400">{{ currentVer.version }} (Bản sửa đổi #{{ currentVer.revision }})</strong> ·
            <code class="mono text-sky-300">{{ currentVer.repo_url }}</code>
          </p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <span class="badge badge-green mono">{{ currentVer.version }} · REV {{ currentVer.revision }}</span>
          <span class="badge badge-blue mono">{{ currentVer.released_at }}</span>
        </div>
      </div>

      <div class="grid grid-cols-1 lg:grid-cols-2 gap-3 items-start">
        <!-- Left Column: Online Update via GitHub URL -->
        <div class="p-3 rounded-lg bg-black/40 border border-white/10 flex flex-col justify-between gap-2.5 min-w-0">
          <div>
            <div class="flex flex-wrap items-center justify-between mb-2 gap-2">
              <span class="text-xs font-bold text-sky-300 uppercase">🌐 Cập Nhật Qua URL Từ GitHub Repository</span>
              <span class="badge badge-purple">ĐỒNG BỘ OTA / GITHUB</span>
            </div>

            <div class="grid grid-cols-1 sm:grid-cols-4 gap-2 mb-2.5">
              <div class="sm:col-span-3">
                <label class="block text-[10px] text-gray-400 uppercase mb-1">URL kho GitHub</label>
                <input
                  v-model="currentVer.repo_url"
                  type="text"
                  class="pro-input w-full mono text-xs"
                  placeholder="https://github.com/neopro90/R3P_Project.git" aria-label="URL kho GitHub" />
              </div>
              <div>
                <label class="block text-[10px] text-gray-400 uppercase mb-1">Nhánh (Branch)</label>
                <input
                  v-model="currentVer.branch"
                  type="text"
                  class="pro-input w-full mono text-xs"
                  placeholder="main" aria-label="Nhánh (Branch)" />
              </div>
            </div>

            <!-- GitHub Check Result Box -->
            <div v-if="ghCheck" class="p-2.5 rounded bg-black/50 border border-sky-500/25 text-[11px] space-y-1 mb-2">
              <div class="flex items-center justify-between gap-2">
                <span class="text-gray-400">Trạng thái kết nối GitHub:</span>
                <span :class="ghCheck.reachable ? 'badge badge-green' : 'badge badge-orange'">
                  {{ ghCheck.reachable ? 'KẾT NỐI THÀNH CÔNG' : 'CHƯA KẾT NỐI / REPO TRỐNG' }}
                </span>
              </div>
              <div class="flex items-center justify-between gap-2">
                <span class="text-gray-400">Phiên bản trên máy / Trên GitHub:</span>
                <span class="mono font-bold text-gray-200">
                  {{ ghCheck.current_version }} (Rev {{ ghCheck.current_revision }}) →
                  <span :class="ghCheck.update_available ? 'text-emerald-400' : 'text-sky-300'">
                    {{ ghCheck.remote_version }} (Rev {{ ghCheck.remote_revision }})
                  </span>
                </span>
              </div>
              <div v-if="ghCheck.commit_sha" class="flex items-center justify-between gap-2">
                <span class="text-gray-400 shrink-0">Commit mới nhất:</span>
                <span class="mono text-purple-300 truncate">{{ ghCheck.commit_sha }} — {{ ghCheck.commit_message }}</span>
              </div>
              <div v-if="ghCheck.changelog" class="text-[10.5px] text-gray-300 pt-1 border-t border-white/5 break-words">
                📝 <strong>Nhật ký thay đổi:</strong> {{ ghCheck.changelog }}
              </div>
            </div>
          </div>

          <div class="flex flex-wrap items-center gap-2 pt-2 border-t border-white/10">
            <button
              type="button"
              class="btn-secondary text-xs min-w-[216px] justify-center"
              :disabled="checkingGh || updatingFromGh"
              @click="checkUpdateFromGitHub"
            >
              {{ checkingGh ? 'Đang kiểm tra GitHub…' : '🔍 Kiểm Tra Bản Mới Trên GitHub' }}
            </button>
            <button
              type="button"
              class="btn-primary text-xs min-w-[234px] justify-center"
              :disabled="updatingFromGh"
              @click="triggerGitHubUpdate('os_bundle')"
            >
              {{ updatingFromGh ? 'Đang tải & cập nhật…' : '⚡ Cập Nhật R3P OS Từ GitHub Ngay' }}
            </button>
            <button
              type="button"
              class="btn-secondary text-xs min-w-[196px] justify-center"
              :disabled="updatingFromGh"
              @click="triggerGitHubUpdate('sysupgrade')"
            >
              📦 Tải Firmware .bin Từ GitHub
            </button>
          </div>
        </div>

        <!-- Right Column: Manual Firmware Upload (.bin / .tar.gz / r3p-api) -->
        <div class="p-3 rounded-lg bg-black/40 border border-white/10 flex flex-col justify-between gap-2.5 min-w-0">
          <div>
            <div class="flex flex-wrap items-center justify-between mb-2 gap-2">
              <span class="text-xs font-bold text-emerald-300 uppercase">📁 Cập Nhật Firmware Thủ Công (Upload File)</span>
              <span class="badge badge-blue">SYSUPGRADE / GÓI OS</span>
            </div>

            <p class="text-[11px] text-gray-400 mb-2">
              Hỗ trợ tải lên file <code class="mono text-sky-300">openwrt-*-sysupgrade.bin</code>, gói cập nhật <code class="mono text-emerald-300">r3p-update-bundle.tar.gz</code> hoặc binary <code class="mono">r3p-api</code>. Hệ thống sẽ tự động kiểm tra mã băm SHA256 và <code class="mono">sysupgrade -T</code>.
            </p>

            <div class="flex flex-col sm:flex-row sm:items-center gap-2 mb-2.5">
              <input
                type="file"
                accept=".bin,.tar.gz,.tgz,.ipk,.apk,*"
                class="pro-input w-full sm:flex-1 text-xs min-w-0 file:mr-2 file:py-1 file:px-2.5 file:rounded file:border-0 file:text-xs file:bg-sky-500/20 file:text-sky-300 hover:file:bg-sky-500/30"
            @change="onFileSelected" aria-label="Chọn tệp firmware để tải lên" />
              <button
                type="button"
                class="btn-primary text-xs whitespace-nowrap min-w-[148px] justify-center shrink-0 w-full sm:w-auto"
                :disabled="!selectedFwFile || uploadingFw"
                @click="uploadManualFirmware"
              >
                {{ uploadingFw ? 'Đang tải lên…' : '⬆ Tải Lên & Kiểm Tra' }}
              </button>
            </div>

            <!-- Staged Firmware Verification Card -->
            <div v-if="stagedFw.present" class="p-2.5 rounded bg-emerald-500/10 border border-emerald-500/30 text-[11px] space-y-1">
              <div class="flex items-center justify-between gap-2">
                <span class="font-bold text-emerald-300 mono truncate">{{ stagedFw.filename }}</span>
                <span :class="stagedFw.valid ? 'badge badge-green' : 'badge badge-orange'">
                  {{ stagedFw.valid ? 'VERIFIED OK' : 'CHECK WARNING' }}
                </span>
              </div>
              <div class="flex justify-between text-gray-300">
                <span>Định dạng: <strong class="mono text-sky-300">{{ stagedFw.format_type }}</strong></span>
                <span>Dung lượng: <strong class="mono">{{ (stagedFw.size_bytes / (1024 * 1024)).toFixed(2) }} MB</strong></span>
              </div>
              <div class="mono text-[10px] text-gray-400 truncate" :title="stagedFw.sha256">
                SHA256: {{ stagedFw.sha256 }}
              </div>
              <div class="text-[10.5px] text-gray-300 break-words">{{ stagedFw.check_msg }}</div>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-white/10">
            <div class="space-y-1">
              <label class="flex items-center gap-1.5 text-xs text-gray-300 cursor-pointer">
                <input v-model="keepSettings" type="checkbox" class="rounded accent-sky-500" />
                <span>Giữ lại toàn bộ cấu hình hiện tại (<code class="mono text-sky-300">sysupgrade -k</code>)</span>
              </label>
              <label v-if="stagedFw.present && !stagedFw.valid" class="flex items-center gap-1.5 text-xs text-amber-300 cursor-pointer">
                <input v-model="forceFlash" type="checkbox" class="rounded accent-amber-500" />
                <span>⚠️ Kiểm tra thất bại — xác nhận Force Flash (vẫn bắt buộc kiểm tra SHA256 & cấu trúc ELF/tar an toàn)</span>
              </label>
            </div>
            <button
              type="button"
              class="btn-danger text-xs px-3.5 min-w-[216px] justify-center"
              :disabled="!stagedFw.present || applyingFw || (!stagedFw.valid && !forceFlash)"
              @click="applyStagedFirmware"
            >
              {{ applyingFw ? 'Đang nạp Firmware…' : '🔥 Áp Dụng / Flash Firmware Ngay' }}
            </button>
          </div>
        </div>
      </div>

      <!-- Firmware Update Activity Logs -->
      <div v-if="fwLogs.length > 0" class="mt-2.5 p-2 rounded bg-black/60 border border-white/5 font-mono text-[10.5px] text-gray-300 max-h-28 overflow-y-auto">
        <div v-for="(line, i) in fwLogs" :key="i" class="leading-relaxed">{{ line }}</div>
      </div>
    </div>

    <!-- 2. Hardware, OS & System Settings Grid -->
    <div class="grid grid-cols-1 md:grid-cols-3 gap-3 items-start">
      <!-- Hardware Specs -->
      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Thông số phần cứng</span>
          <span class="badge badge-blue">MT7621AT</span>
        </div>

        <div class="space-y-1.5 text-[11.5px]">
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Mẫu bo mạch</span>
            <span class="font-medium text-gray-200">Xiaomi Mi Router 3 Pro (R3P)</span>
          </div>
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">CPU SoC</span>
            <span class="mono text-gray-200">MT7621AT 880MHz (2C/4T)</span>
          </div>
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Bộ nhớ RAM</span>
            <span
              class="mono text-emerald-400"
              :title="system.ramReserved > 0 ? `Vật lý ${system.ramPhysical} MB DDR3 (${system.ramTotal} MB khả dụng cho HĐH, ${system.ramReserved} MB giữ cho Kernel/DMA)` : ''"
            >
              {{ system.ramTotal ? `${(system.ramUsed || 0).toFixed(0)} / ${system.ramTotal.toFixed(0)} MB OS · ${system.ramPhysical || system.ramTotal} MB DDR3` : '—' }}
            </span>
          </div>
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Chip flash</span>
            <span class="mono text-purple-400">ESMT F59L2G81A 256MB SLC</span>
          </div>
          <div class="flex justify-between py-1">
            <span class="text-gray-400">Wi-Fi / Switch</span>
            <span class="mono text-gray-300">MT7615N 4x4 · MT7530 GbE</span>
          </div>
        </div>
      </div>

      <!-- OS & Kernel Info -->
      <div class="pro-card">
        <div class="pro-card-header">
          <span class="pro-card-title">Hệ điều hành & Kernel</span>
          <span class="badge badge-green">ĐANG CHẠY</span>
        </div>

        <div class="space-y-1.5 text-[11.5px]">
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Phiên bản R3P OS</span>
            <span class="font-semibold text-emerald-400 mono">{{ currentVer.version }} (Rev {{ currentVer.revision }})</span>
          </div>
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Bản phân phối</span>
            <span class="font-semibold text-sky-400">OpenWrt {{ system.firmwareVersion || '—' }}</span>
          </div>
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Nhân Linux</span>
            <span class="mono text-emerald-400">{{ system.kernel || '—' }}</span>
          </div>
          <div class="flex justify-between py-1 border-b border-white/5">
            <span class="text-gray-400">Tải trung bình</span>
            <span class="mono text-gray-300">{{ system.loadAvg.map(n => n.toFixed(2)).join(' / ') }}</span>
          </div>
          <div class="flex justify-between py-1">
            <span class="text-gray-400">Thời gian hoạt động</span>
            <span class="mono text-amber-400">{{ system.uptimeFormatted || '—' }}</span>
          </div>
        </div>
      </div>

      <!-- Editable System Identity -->
      <form class="pro-card flex flex-col justify-between" @submit.prevent="saveSystemSettings">
        <div>
          <div class="pro-card-header">
            <span class="pro-card-title">Danh tính hệ thống & Múi giờ</span>
            <span class="badge badge-purple">UCI SYSTEM</span>
          </div>

          <div class="space-y-2 text-[12px]">
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Tên máy router</label>
              <input v-model="editHostname" type="text" required class="w-full pro-input mono" aria-label="Tên máy router" />
            </div>
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1">Múi Giờ Hệ Thống (Timezone POSIX)</label>
              <select v-model="editTimezone" class="w-full pro-input mono" aria-label="Múi Giờ Hệ Thống (Timezone POSIX)">
                <option value="ICT-7">Asia/Ho_Chi_Minh (GMT+7 · Việt Nam / Indochina)</option>
                <option value="UTC">UTC (GMT+0 · Giờ Quốc Tế Phối Hợp)</option>
                <option value="CST-8">Asia/Singapore / Thượng Hải (GMT+8)</option>
                <option value="JST-9">Asia/Tokyo (GMT+9)</option>
              </select>
            </div>
          </div>
        </div>

        <div class="mt-3 pt-2 border-t border-white/5 flex justify-end">
          <button type="submit" :disabled="savingSettings" class="btn-primary text-[11px] min-w-[164px] justify-center">
            {{ savingSettings ? 'Applying…' : 'Lưu Tên máy & Timezone' }}
          </button>
        </div>
      </form>
    </div>

    <!-- 2.5 Embedded Firmware Settings Database & Auto Backup -->
    <div class="pro-card">
      <div class="pro-card-header flex-wrap gap-2">
        <div class="flex items-center gap-2">
          <span class="pro-card-title">CSDL cấu hình firmware & Sao lưu tự động</span>
          <span v-if="dbSummary" class="badge badge-green mono text-[10px]">{{ dbSummary.engine.toUpperCase() }} v{{ dbSummary.schema_version }}</span>
          <span v-if="autoBackupConfig.enabled" class="badge badge-blue text-[10px]">⏰ Tự động sao lưu: BẬT</span>
        </div>
        <div class="flex items-center gap-1.5">
          <button
            v-if="dbActiveTab === 'overview'"
            type="button"
            class="btn-secondary text-[11px] py-1 px-2.5"
            :disabled="syncingDb"
            @click="syncSettingsDatabase"
          >
            {{ syncingDb ? 'Đang đồng bộ…' : 'Sync & Migrate DB ↻' }}
          </button>
          <button
            v-if="dbActiveTab === 'autobackup'"
            type="button"
            class="btn-secondary text-[11px] py-1 px-2.5 text-sky-400 hover:text-white"
            :disabled="runningAutoBackup"
            @click="runAutoBackupNow"
          >
            {{ runningAutoBackup ? '⏳ Đang sao lưu…' : '▶ Chạy Sao Lưu Ngay' }}
          </button>
        </div>
      </div>

      <!-- Thin horizontal tabs: Database Overview | Auto Backup -->
      <div class="flex items-center gap-1.5 border-b border-white/10 mb-3 pb-1">
        <button
          type="button"
          class="px-3 py-1.5 rounded-t text-xs font-bold transition-all cursor-pointer flex items-center gap-1.5"
          :class="dbActiveTab === 'overview'
            ? 'border-b-2 border-sky-400 text-sky-300 bg-sky-950/30'
            : 'text-gray-400 hover:text-gray-200'"
          @click="dbActiveTab = 'overview'"
        >
          <span>📊 Tổng Quan CSDL BoltDB</span>
        </button>
        <button
          type="button"
          class="px-3 py-1.5 rounded-t text-xs font-bold transition-all cursor-pointer flex items-center gap-1.5"
          :class="dbActiveTab === 'autobackup'
            ? 'border-b-2 border-sky-400 text-sky-300 bg-sky-950/30'
            : 'text-gray-400 hover:text-gray-200'"
          @click="dbActiveTab = 'autobackup'"
        >
          <span>⏰ Tự Động Sao Lưu (Auto Backup)</span>
          <span
            v-if="autoBackupConfig.enabled"
            class="w-2 h-2 rounded-full bg-emerald-400 animate-pulse"
            title="Đang bật lịch tự động sao lưu"
          ></span>
        </button>
      </div>

      <!-- Tab 1: Database Overview -->
      <div v-if="dbActiveTab === 'overview' && dbSummary" class="space-y-2">
        <div class="grid grid-cols-2 md:grid-cols-4 gap-2 text-[11.5px] mb-2">
          <div class="p-2 rounded bg-black/40 border border-white/5">
            <div class="text-gray-400 text-[10px] uppercase">Tệp CSDL</div>
            <div class="mono text-sky-300 font-semibold truncate" :title="dbSummary.path">{{ dbSummary.path || '—' }}</div>
          </div>
          <div class="p-2 rounded bg-black/40 border border-white/5">
            <div class="text-gray-400 text-[10px] uppercase">Dung Lượng</div>
            <div class="mono text-emerald-400 font-bold">{{ (dbSummary.size_bytes / 1024).toFixed(1) }} KB</div>
          </div>
          <div class="p-2 rounded bg-black/40 border border-white/5">
            <div class="text-gray-400 text-[10px] uppercase">Tổng Tham Số</div>
            <div class="mono text-amber-300 font-bold">{{ dbSummary.total_keys }} khoá</div>
          </div>
          <div class="p-2 rounded bg-black/40 border border-white/5">
            <div class="text-gray-400 text-[10px] uppercase">Di Trú JSON Cũ</div>
            <div class="mono text-gray-200 truncate" :title="dbSummary.migrated_at || 'Chưa chạy'">
              {{ dbSummary.migrated_at ? dbSummary.migrated_at.slice(0, 19).replace('T', ' ') : 'Đã sẵn sàng' }}
            </div>
          </div>
        </div>
        <div class="flex flex-wrap gap-1.5 text-[10.5px]">
          <span
            v-for="(cnt, bkt) in dbSummary.buckets"
            :key="bkt"
            class="px-2 py-0.5 rounded bg-white/5 border border-white/10 mono text-gray-300"
          >
            {{ bkt }}: <strong class="text-sky-300">{{ cnt }}</strong>
          </span>
        </div>
      </div>

      <!-- Tab 2: Auto Backup Configuration & History -->
      <div v-else-if="dbActiveTab === 'autobackup'" class="space-y-3 text-xs">
        <div class="p-3 rounded-lg bg-[var(--bg-surface)] border border-sky-500/25 space-y-3">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-white/10 pb-2">
            <div class="flex items-center gap-2">
              <label class="flex items-center gap-2 cursor-pointer font-bold text-sky-300 text-xs">
                <input v-model="autoBackupConfig.enabled" type="checkbox" class="rounded accent-sky-500 w-4 h-4 cursor-pointer" />
                <span>Bật Tự Động Sao Lưu Theo Lịch Hệ Thống (Auto Backup)</span>
              </label>
            </div>
            <RouterLink to="/automation" class="text-[11px] text-sky-400 hover:underline font-semibold flex items-center gap-1">
              <span>Xem tại tab Lịch Tự Động Hóa Cron (/etc/crontabs/root) →</span>
            </RouterLink>
          </div>

          <div class="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-4 gap-3">
            <!-- 1. Schedule -->
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1 font-semibold">1. Lịch Chạy Cron</label>
              <select
                v-model="selectedSchedulePreset"
                class="pro-input mono text-xs w-full mb-1"
                @change="onSchedulePresetChange" aria-label="1. Lịch Chạy Cron">
                <option value="0 2 * * *">Hàng ngày lúc 02:00 sáng (Khuyên dùng)</option>
                <option value="0 3 * * *">Hàng ngày lúc 03:00 sáng</option>
                <option value="0 4 * * *">Hàng ngày lúc 04:00 sáng</option>
                <option value="0 */12 * * *">Mỗi 12 giờ một lần</option>
                <option value="0 2 * * 0">Hàng tuần (Chủ Nhật lúc 02:00)</option>
                <option value="custom">-- Tùy chỉnh biểu thức Cron --</option>
              </select>
              <div v-if="selectedSchedulePreset === 'custom'" class="mt-1">
                <input
                  v-model="customScheduleInput"
                  type="text"
                  class="pro-input mono text-xs w-full"
                  placeholder="Ví dụ: 30 1 * * *"
            @input="onCustomScheduleInput" aria-label="Biểu thức Cron tùy chỉnh" />
                <span class="text-[10px] text-gray-400">Chuẩn 5 trường: phút giờ ngày tháng thứ</span>
              </div>
            </div>

            <!-- 2. Backup Type -->
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1 font-semibold">2. Loại Sao Lưu</label>
              <select v-model="autoBackupConfig.backup_type" class="pro-input text-xs w-full" aria-label="2. Loại Sao Lưu">
                <option value="full">📦 Toàn Hệ Thống (sysupgrade -b kèm mật khẩu/ssh)</option>
                <option value="config">🛡️ Cấu Hình An Toàn (Đã lọc bỏ mật khẩu nhạy cảm)</option>
                <option value="db">💾 Chỉ Cơ Sở Dữ Liệu BoltDB (settings.db snapshot)</option>
              </select>
            </div>

            <!-- 3. Target Directory (Ưu tiên /mnt/sda1/) -->
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1 font-semibold">3. Thư Mục Lưu Trữ</label>
              <input
                v-model="autoBackupConfig.target_dir"
                type="text"
                class="pro-input mono text-xs w-full mb-1"
                placeholder="/mnt/sda1/backups" aria-label="3. Thư Mục Lưu Trữ" />
              <div class="flex items-center gap-1 flex-wrap text-[10px]">
                <span class="text-gray-400">Gợi ý:</span>
                <button
                  type="button"
                  class="text-sky-400 hover:underline cursor-pointer"
                  @click="autoBackupConfig.target_dir = '/mnt/sda1/backups'"
                >
                  /mnt/sda1/backups
                </button>
                <span class="text-gray-600">|</span>
                <button
                  type="button"
                  class="text-sky-400 hover:underline cursor-pointer"
                  @click="autoBackupConfig.target_dir = '/mnt/sda1/backup/router'"
                >
                  /mnt/sda1/backup/router
                </button>
                <span class="text-gray-600">|</span>
                <button
                  type="button"
                  class="text-sky-400 hover:underline cursor-pointer"
                  @click="autoBackupConfig.target_dir = '/overlay/backups'"
                >
                  /overlay/backups
                </button>
              </div>
            </div>

            <!-- 4. Retention Days -->
            <div>
              <label class="block text-[10.5px] text-gray-400 uppercase mb-1 font-semibold">4. Thời Gian Lưu Tối Đa</label>
              <select v-model.number="autoBackupConfig.retention_days" class="pro-input text-xs w-full" aria-label="4. Thời Gian Lưu Tối Đa">
                <option :value="7">Giữ trong 7 ngày (Tự xóa bản cũ)</option>
                <option :value="14">Giữ trong 14 ngày</option>
                <option :value="30">Giữ trong 30 ngày (Khuyên dùng)</option>
                <option :value="60">Giữ trong 60 ngày</option>
                <option :value="90">Giữ trong 90 ngày</option>
                <option :value="0">Không giới hạn (Không tự xóa)</option>
              </select>
            </div>

            <div class="md:col-span-2 lg:col-span-4 p-3 rounded-xl border" style="background: var(--bg-surface); border-color: var(--border-subtle)">
              <label class="flex items-start gap-2.5 cursor-pointer">
                <input v-model="autoBackupConfig.encrypt" type="checkbox" class="mt-0.5 rounded accent-sky-500 w-4 h-4 shrink-0" />
                <span>
                  <span class="font-semibold block text-[12px]">Mã hoá bản sao lưu tự động</span>
                  <span class="text-[11px]" style="color: var(--text-muted)">Bản sao lưu đầy đủ chứa mật khẩu, khoá API, TLS key và toàn bộ cấu hình nhạy cảm. Bản mã hoá dùng định dạng .r3pbak và cần mật khẩu để khôi phục.</span>
                </span>
              </label>
              <div v-if="autoBackupConfig.encrypt" class="mt-3 max-w-md">
                <label for="autobackup-passphrase" class="block text-[11px] font-semibold mb-1" style="color: var(--text-secondary)">Mật khẩu mã hoá (tối thiểu 10 ký tự)</label>
                <input
                  id="autobackup-passphrase"
                  v-model="autoBackupConfig.passphrase"
                  type="password"
                  autocomplete="new-password"
                  class="pro-input mono w-full"
                  placeholder="Nhập mật khẩu mới hoặc giữ nguyên giá trị đã lưu"
                />
                <p class="text-[10.5px] mt-1" style="color: var(--text-muted)">Giá trị đã lưu được máy chủ trả về ở dạng che. Nhập mật khẩu mới để thay đổi; nếu không đổi, hệ thống giữ mật khẩu hiện tại.</p>
              </div>
            </div>
          </div>

          <div class="flex flex-wrap items-center justify-between gap-2 pt-2 border-t border-white/10 text-[11px]">
            <div class="text-gray-400">
              <span v-if="autoBackupConfig.last_run">
                Lần chạy gần nhất: <strong class="text-emerald-400 mono">{{ autoBackupConfig.last_run }}</strong>
                ({{ autoBackupConfig.last_status }})
              </span>
              <span v-else>Chưa có lịch sử sao lưu tự động.</span>
            </div>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="btn-primary text-xs py-1.5 px-4 font-bold shadow"
                :disabled="savingAutoBackup"
                @click="saveAutoBackup"
              >
                {{ savingAutoBackup ? '⏳ Đang lưu & đồng bộ cron…' : '💾 Lưu Cài Đặt Tự Động Sao Lưu' }}
              </button>
            </div>
          </div>
        </div>

        <!-- Backups List Table in target_dir -->
        <div class="space-y-1.5">
          <div class="flex items-center justify-between">
            <span class="font-bold text-gray-300 text-xs flex items-center gap-1.5">
              <span>📁 Danh Sách Bản Sao Lưu Trong</span>
              <code class="text-emerald-400 text-[11px] mono">{{ autoBackupConfig.target_dir }}</code>
              <span class="badge badge-purple mono text-[10px]">{{ existingBackups.length }} tệp</span>
            </span>
            <button
              type="button"
              class="btn-secondary text-[10px] py-0.5 px-2 cursor-pointer"
              :disabled="loadingAutoBackup"
              @click="fetchAutoBackup"
            >
              Làm mới ↻
            </button>
          </div>

          <div class="overflow-x-auto rounded border border-white/10">
            <table class="pro-table text-xs">
              <thead>
                <tr>
                  <th>Tên Bản Sao Lưu</th>
                  <th>Loại</th>
                  <th>Dung Lượng</th>
                  <th>Thời Gian Tạo</th>
                  <th class="text-right">Thao Tác</th>
                </tr>
              </thead>
              <tbody>
                <tr v-if="!existingBackups.length">
                  <td colspan="5" class="text-center text-gray-500 py-3">
                    Chưa có file sao lưu nào trong thư mục <code>{{ autoBackupConfig.target_dir }}</code>. Nhấn "▶ Chạy Sao Lưu Ngay" để tạo bản đầu tiên!
                  </td>
                </tr>
                <tr v-for="b in existingBackups" :key="b.name">
                  <td class="mono font-semibold text-sky-300 truncate max-w-[280px]" :title="b.name">
                    {{ b.name }}
                  </td>
                  <td>
                    <span
                      class="badge"
                      :class="b.type === 'full' ? 'badge-blue' : (b.type === 'config' ? 'badge-green' : 'badge-orange')"
                    >
                      {{ b.type === 'full' ? 'Toàn Diện' : (b.type === 'config' ? 'Cấu Hình' : 'BoltDB') }}
                    </span>
                  </td>
                  <td class="mono text-emerald-400">
                    {{ b.size_bytes > 1048576 ? (b.size_bytes / 1048576).toFixed(2) + ' MB' : (b.size_bytes / 1024).toFixed(1) + ' KB' }}
                  </td>
                  <td class="mono text-gray-300">{{ b.mod_time }}</td>
                  <td class="text-right space-x-1.5">
                    <button
                      type="button"
                      class="btn-secondary text-[10.5px] py-0.5 px-2"
                      title="Tải file sao lưu này về máy tính"
                      @click="downloadBackupItem(b)"
                    >
                      ↓ Tải Về
                    </button>
                    <button
                      type="button"
                      class="btn-danger text-[10.5px] py-0.5 px-2"
                      :disabled="deletingBackupFile === b.name"
                      title="Xóa file sao lưu này khỏi ổ đĩa"
                      @click="deleteBackupItem(b)"
                     aria-label="Xóa file sao lưu này khỏi ổ đĩa">
                      {{ deletingBackupFile === b.name ? 'Đang xóa…' : 'Xóa' }}
                    </button>
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
      </div>
    </div>

    <!-- 3. Power, Backup & Memory Maintenance -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Bảo trì, nhật ký & khởi động lại</span>
      </div>

      <div class="flex flex-wrap items-center gap-2.5">
        <button type="button" class="btn-secondary text-[11.5px]" @click="flushRam"> Giải phóng cache bộ nhớ (drop_caches) </button>

        <!-- Restore Config Button & Hidden File Input -->
        <input
          ref="restoreFileInput"
          type="file"
          accept=".tar.gz,.gz,.r3pbak,application/gzip,application/x-gzip,application/octet-stream"
          aria-label="Chọn tệp sao lưu để khôi phục"
          class="hidden"
          @change="handleRestoreFileChange"
        />
        <button
          type="button"
          class="btn-secondary text-[11.5px] border-amber-500/40 text-amber-300 hover:bg-amber-500/10 flex items-center gap-1.5 cursor-pointer font-medium min-w-[208px] justify-center"
          :disabled="restoringConfig"
          @click="openRestorePicker"
        >
          <span>↑</span>
          <span>{{ restoringConfig ? 'Đang nạp file...' : 'Khôi phục cấu hình (.tar.gz / .r3pbak)' }}</span>
        </button>

        <button type="button" class="btn-secondary text-[11.5px] min-w-[144px] justify-center" :disabled="loadingLogs" @click="fetchLogs">
          {{ loadingLogs ? 'Đang đọc log…' : 'Làm mới nhật ký ↻' }}
        </button>

        <button
          type="button"
          class="px-3 py-1.5 rounded bg-red-500/20 hover:bg-red-500/30 text-red-300 border border-red-500/40 font-semibold text-[11.5px] transition cursor-pointer min-w-[146px] text-center"
          :disabled="clearingLogs"
          @click="clearAllLogs"
        >
          {{ clearingLogs ? 'Đang xóa...' : '🗑 Xóa sạch log' }}
        </button>

        <button
          v-if="!rebootConfirm"
          type="button"
          class="btn-danger text-[11.5px] ml-auto min-w-[120px] justify-center"
          @click="rebootConfirm = true"
        >
          Khởi động lại router…
        </button>

        <div v-else class="flex items-center gap-2 bg-red-500/20 border border-red-500/30 px-3 py-1 rounded ml-auto">
          <span class="text-[11.5px] text-red-200 font-semibold">Xác nhận khởi động lại router?</span>
          <button
            type="button"
            :disabled="rebooting"
            class="btn-danger text-[11px] py-0.5 px-2 min-w-[104px] justify-center"
            @click="triggerReboot"
          >
            {{ rebooting ? 'Đang khởi động lại…' : 'Khởi động lại ngay' }}
          </button>
          <button
            type="button"
            class="btn-secondary text-[11px] py-0.5 px-2"
            @click="rebootConfirm = false"
          >
            Hủy
          </button>
        </div>
      </div>
    </div>

    <!-- 3b. Config backup: safe archive and encrypted full archive -->
    <div class="pro-card">
      <div class="pro-card-header">
        <span class="pro-card-title">Sao lưu cấu hình</span>
      </div>
      <div class="grid grid-cols-1 lg:grid-cols-2 gap-4">
        <div class="surface-panel p-4 space-y-3">
          <div>
            <h3 class="text-sm font-bold">Sao lưu an toàn</h3>
            <p class="text-xs mt-1" style="color: var(--text-muted)">
              Tải bản sao lưu cấu hình đã được lược bỏ mật khẩu, khoá API, TLS key và các bí mật khác. Phù hợp để chia sẻ hoặc lưu trữ thông thường.
            </p>
          </div>
          <button
            type="button"
            class="btn-primary"
            :disabled="downloadingBackup"
            @click="downloadBackup"
          >
            {{ downloadingBackup ? 'Đang nén bản sao lưu…' : 'Tải bản sao lưu an toàn (.tar.gz)' }}
          </button>
        </div>

        <form class="surface-panel p-4 space-y-3" @submit.prevent="downloadEncryptedBackup">
          <div>
            <h3 class="text-sm font-bold">Sao lưu đầy đủ (mã hoá)</h3>
            <p class="text-xs mt-1" style="color: var(--accent-warning)">
              <strong>Cảnh báo:</strong> bản sao lưu này chứa toàn bộ bí mật của router. Chỉ tải khi thực sự cần và bảo quản tệp .r3pbak cẩn thận.
            </p>
          </div>
          <div>
            <label for="backup-passphrase" class="block text-[11px] font-semibold uppercase tracking-wider mb-1" style="color: var(--text-muted)">Mật khẩu mã hoá (tối thiểu 10 ký tự)</label>
            <input
              id="backup-passphrase"
              v-model="backupPassphrase"
              type="password"
              autocomplete="new-password"
              minlength="10"
              required
              class="pro-input mono w-full"
              placeholder="Nhập mật khẩu mã hoá"
            />
          </div>
          <div>
            <label for="backup-passphrase-confirm" class="block text-[11px] font-semibold uppercase tracking-wider mb-1" style="color: var(--text-muted)">Nhập lại mật khẩu</label>
            <input
              id="backup-passphrase-confirm"
              v-model="backupPassphraseConfirm"
              type="password"
              autocomplete="new-password"
              minlength="10"
              required
              class="pro-input mono w-full"
              placeholder="Nhập lại mật khẩu mã hoá"
            />
          </div>
          <button
            type="submit"
            class="btn-danger"
            :disabled="downloadingEncrypted || validateBackupPassphrase(backupPassphrase) !== null || backupPassphrase !== backupPassphraseConfirm"
          >
            {{ downloadingEncrypted ? 'Đang tạo bản sao lưu đầy đủ…' : 'Tải bản sao lưu đầy đủ (.r3pbak)' }}
          </button>
        </form>
      </div>
    </div>

    <!-- Modal Xác Nhận Restore Config -->
    <div
      v-if="restoreModalOpen"
      class="modal-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="restore-dialog-title"
      v-modal="{ onClose: () => { restoreModalOpen = false; selectedRestoreFile = null } }"
      @click.self="restoreModalOpen = false; selectedRestoreFile = null"
    >
      <div class="modal-panel max-w-md p-5 space-y-4">
        <div class="flex items-center gap-2 text-amber-400 font-bold text-base">
          <span class="text-lg">⚠️</span>
          <span id="restore-dialog-title">Khôi Phục Cấu Hình Router</span>
        </div>
        <div class="text-xs text-gray-300 space-y-2">
          <p>Bạn sắp nạp lại toàn bộ cấu hình từ file backup:</p>
          <div class="px-3 py-2 rounded bg-black/60 border border-gray-700 font-mono text-emerald-400 text-[11.5px] break-all">
              {{ selectedRestoreFile?.name }} ({{ ((selectedRestoreFile?.size || 0) / 1024).toFixed(1) }} KB)
          </div>
          <p class="text-gray-400 leading-relaxed">
            Hệ thống sẽ nạp lại mật khẩu root, mạng Wi-Fi, tường lửa, DNS, DuckDNS và cơ sở dữ liệu trợ lý AI từ bản sao lưu này.
          </p>
          <p v-if="isEncryptedBackupFilename(selectedRestoreFile?.name)" class="text-amber-300 leading-relaxed">
            Tệp .r3pbak được mã hoá. Nhập mật khẩu đã dùng khi tạo bản sao lưu.
          </p>
        </div>
        <div v-if="isEncryptedBackupFilename(selectedRestoreFile?.name)">
          <label for="restore-passphrase" class="block text-[11px] font-semibold uppercase tracking-wider mb-1" style="color: var(--text-muted)">Mật khẩu giải mã</label>
          <input
            id="restore-passphrase"
            v-model="restorePassphrase"
            type="password"
            autocomplete="current-password"
            class="pro-input mono w-full"
            placeholder="Nhập mật khẩu của tệp .r3pbak"
          />
        </div>
        <div class="flex items-center gap-2 pt-2 border-t border-gray-800">
          <input id="restoreRebootCheck" v-model="restoreReboot" type="checkbox" class="accent-sky-500 rounded cursor-pointer" />
          <label for="restoreRebootCheck" class="text-xs text-gray-300 cursor-pointer select-none font-medium">
            Khởi động lại Router ngay sau khi nạp (Khuyên dùng)
          </label>
        </div>
        <div class="flex justify-end gap-2.5 pt-2">
          <button
            type="button"
            class="btn-secondary text-xs"
            :disabled="restoringConfig"
            @click="restoreModalOpen = false; selectedRestoreFile = null; restorePassphrase = ''"
          >
            Hủy Bỏ
          </button>
          <button
            type="button"
            class="btn-danger"
            :disabled="restoringConfig"
            @click="executeRestore"
          >
            {{ restoringConfig ? 'Đang nạp file...' : 'Xác nhận khôi phục' }}
          </button>
        </div>
      </div>
    </div>

    <!-- 4. Kernel & System Log Terminal -->
    <div class="pro-card">
      <div class="pro-card-header flex-wrap gap-2">
        <div class="flex items-center gap-2">
          <span class="pro-card-title">Nhật ký hệ thống & kernel (/sbin/logread · {{ filteredLogs.length }} dòng)</span>
          <span class="text-[11px] text-gray-400 hidden sm:inline">(Mới nhất ở trên cùng)</span>
        </div>
        <div class="flex items-center gap-2">
          <button
            type="button"
            class="px-2.5 py-1 text-[11px] rounded bg-red-500/20 hover:bg-red-500/30 text-red-300 border border-red-500/40 transition font-semibold cursor-pointer"
            :disabled="clearingLogs"
            @click="clearAllLogs"
          >
            {{ clearingLogs ? 'Đang xóa...' : '🗑 Xóa Log' }}
          </button>
          <input
            v-model="logFilter"
            type="search"
            class="pro-input w-56 mono text-[11px]"
            placeholder="Tìm kiếm dòng log…" aria-label="Tìm kiếm dòng log…" />
        </div>
      </div>

      <div class="bg-black/60 rounded border border-white/5 p-2 font-mono text-[10.5px] text-gray-300 h-64 overflow-y-auto space-y-0.5">
        <div v-if="loadingLogs" class="text-gray-500">Đang đọc /sbin/logread…</div>
        <div v-else-if="!filteredLogs.length" class="text-gray-500">Không có dòng nhật ký phù hợp.</div>
        <div v-for="(l, idx) in filteredLogs" :key="idx" class="leading-tight hover:bg-white/[0.04] px-1 rounded">
          <span class="text-sky-500 select-none">›</span> {{ l }}
        </div>
      </div>
    </div>
  </div>
</template>
