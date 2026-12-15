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
