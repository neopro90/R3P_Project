import { describe, expect, it } from 'vitest'
import {
  NEW_PASSWORD_MIN_LENGTH,
  BACKUP_PASSPHRASE_MIN_LENGTH,
  extractAdblockSummary,
  isEncryptedBackupFilename,
  validateBackupPassphrase,
  validateNewPassword,
} from '@/utils/r3p'

describe('v1.1.37 UI helpers', () => {
  it('enforces the backup passphrase minimum length', () => {
    expect(validateBackupPassphrase('123456789')).toBeTruthy()
    expect(validateBackupPassphrase('1234567890')).toBeNull()
    expect(validateBackupPassphrase('x'.repeat(BACKUP_PASSPHRASE_MIN_LENGTH))).toBeNull()
  })

  it('enforces the new access-password minimum length', () => {
    expect(validateNewPassword('short')).toBeTruthy()
    expect(validateNewPassword('x'.repeat(NEW_PASSWORD_MIN_LENGTH - 1))).toBeTruthy()
    expect(validateNewPassword('x'.repeat(NEW_PASSWORD_MIN_LENGTH))).toBeNull()
  })

  it('detects encrypted .r3pbak restore files case-insensitively', () => {
    expect(isEncryptedBackupFilename('r3p-full.r3pbak')).toBe(true)
    expect(isEncryptedBackupFilename('R3P-FULL.R3PBAK')).toBe(true)
    expect(isEncryptedBackupFilename('r3p-backup.tar.gz')).toBe(false)
    expect(isEncryptedBackupFilename(null)).toBe(false)
  })

  it('reads the dashboard adblock payload with the real live schema', () => {
    expect(
      extractAdblockSummary({
        config: { enabled: true, total_blocked: 250000 },
        active_rules: 240000,
        blocked_hits: 1234,
      }),
    ).toEqual({ enabled: true, activeRules: 240000, blockedHits: 1234 })
  })

  it('falls back to legacy adblock fields without inventing a rule count', () => {
    expect(
      extractAdblockSummary({
        enabled: true,
        stats: { blocked: 5 },
        config: { enabled: true, total_blocked: 7000 },
      }),
    ).toEqual({ enabled: true, activeRules: 7000, blockedHits: 5 })
    expect(extractAdblockSummary({ enabled: true, stats: { blocked: 5 } })).toEqual({
      enabled: true,
      activeRules: 0,
      blockedHits: 5,
    })
    expect(extractAdblockSummary(null)).toEqual({ enabled: false, activeRules: 0, blockedHits: 0 })
  })
})
