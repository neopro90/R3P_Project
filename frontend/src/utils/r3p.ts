/**
 * Small, pure helpers shared by the v1.1.37 backup/security and dashboard
 * contracts. Kept dependency-free so they can be unit tested directly.
 */

export const BACKUP_PASSPHRASE_MIN_LENGTH = 10
export const NEW_PASSWORD_MIN_LENGTH = 12

export function validateBackupPassphrase(value: string): string | null {
  if (!value || value.length < BACKUP_PASSPHRASE_MIN_LENGTH) {
    return `Mật khẩu mã hoá phải có ít nhất ${BACKUP_PASSPHRASE_MIN_LENGTH} ký tự.`
  }
  return null
}

export function validateNewPassword(value: string): string | null {
  if (!value || value.length < NEW_PASSWORD_MIN_LENGTH) {
    return `Mật khẩu phải có ít nhất ${NEW_PASSWORD_MIN_LENGTH} ký tự.`
  }
  return null
}

export function isEncryptedBackupFilename(name: string | null | undefined): boolean {
  return /\.r3pbak$/i.test((name || '').trim())
}

export interface AdblockDashboardPayload {
  enabled?: boolean
  active_rules?: number
  blocked_hits?: number
  stats?: { blocked?: number }
  config?: { enabled?: boolean; total_blocked?: number }
}

export interface AdblockSummary {
  enabled: boolean
  activeRules: number
  blockedHits: number
}

/**
 * The dashboard widget used to read `enabled`/`stats`, but the live API returns
 * `config.enabled`, `active_rules` and `blocked_hits`. Normalise both shapes.
 */
export function extractAdblockSummary(payload: AdblockDashboardPayload | null | undefined): AdblockSummary {
  const enabled = Boolean(payload?.config?.enabled ?? payload?.enabled ?? false)
  const rulesValue = payload?.active_rules ?? payload?.config?.total_blocked ?? 0
  const blockedValue = payload?.blocked_hits ?? payload?.stats?.blocked ?? 0
  const activeRules = Number(rulesValue)
  const blockedHits = Number(blockedValue)
  return {
    enabled,
    activeRules: Number.isFinite(activeRules) ? activeRules : 0,
    blockedHits: Number.isFinite(blockedHits) ? blockedHits : 0,
  }
}

export interface StorageVolumeLike {
  total_kb?: number
  used_kb?: number
  avail_kb?: number
  percent?: number
}

/**
 * Computes the accurate usage percentage of a disk volume from raw KB counters
 * (avoiding BusyBox / integer truncation that displays non-empty large drives as 0%).
 */
export function computeVolumePercent(vol: StorageVolumeLike | null | undefined): number {
  if (!vol) return 0
  const total = Number(vol.total_kb ?? 0)
  const used = Number(vol.used_kb ?? 0)
  if (Number.isFinite(total) && total > 0 && Number.isFinite(used) && used >= 0) {
    return Math.min(100, Math.max(0, (used / total) * 100))
  }
  const fallback = Number(vol.percent ?? 0)
  if (!Number.isFinite(fallback) || fallback <= 0) return 0
  return Math.min(100, Math.max(0, fallback))
}

/**
 * Formats volume percentage cleanly: preserves sub-1% values (e.g. "0.18%" on a 500GB SSD
 * with 850 MB of files) instead of rounding down to "0%".
 */
export function formatVolumePercent(vol: StorageVolumeLike | null | undefined): string {
  if (!vol) return '0%'
  const used = Number(vol.used_kb ?? 0)
  const pct = computeVolumePercent(vol)
  if (pct <= 0) return '0%'
  if (used > 0 && pct < 0.01) return '<0.01%'
  if (pct < 1) return `${pct.toFixed(2)}%`
  if (pct < 10) return `${pct.toFixed(1)}%`
  return `${Math.round(pct)}%`
}

/**
 * Computes a visually honest progress-bar width percentage so non-empty large drives
 * never look completely empty at 0px width.
 */
export function computeVolumeBarWidth(vol: StorageVolumeLike | null | undefined): number {
  if (!vol) return 0
  const used = Number(vol.used_kb ?? 0)
  const pct = computeVolumePercent(vol)
  if (pct <= 0 && used <= 0) return 0
  return Math.min(100, Math.max(3, pct))
}

export function formatStorageKB(kb: number | undefined): string {
  if (!kb || !Number.isFinite(kb) || kb <= 0) return '0 MB'
  if (kb >= 1024 * 1024 * 1024) return `${(kb / (1024 * 1024 * 1024)).toFixed(2)} TB`
  if (kb >= 1024 * 1024) return `${(kb / (1024 * 1024)).toFixed(1)} GB`
  if (kb >= 1024) return `${(kb / 1024).toFixed(1)} MB`
  return `${Math.round(kb)} KB`
}
